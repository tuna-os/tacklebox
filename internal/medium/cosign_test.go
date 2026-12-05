//go:build !js

package medium

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/secure-systems-lab/go-securesystemslib/dsse"
	"github.com/sigstore/sigstore-go/pkg/fulcio/certificate"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/testing/ca"
	"github.com/sigstore/sigstore-go/pkg/verify"
	"google.golang.org/protobuf/encoding/protojson"

	protobundle "github.com/sigstore/protobuf-specs/gen/pb-go/bundle/v1"
	common "github.com/sigstore/protobuf-specs/gen/pb-go/common/v1"
	protodsse "github.com/sigstore/protobuf-specs/gen/pb-go/dsse"
)

const (
	cosignTestIdentity = "https://github.com/tuna-os/tacklebox/.github/workflows/build-installer.yml@refs/heads/main"
	cosignTestIssuer   = DefaultIssuer
	cosignTestRef      = "ghcr.io/tuna-os/example-installer:stable"
	// cosignTestSource is the repository of the signing run that the fixture
	// certificates record, as Fulcio does for a GitHub Actions run.
	cosignTestSource    = DefaultSourceRepository
	cosignTestSourceRef = DefaultSourceRef
)

// testRoots is a trust root with one Fulcio chain and no logs.
type testRoots struct {
	root.BaseTrustedMaterial
	cas []root.CertificateAuthority
}

func (r *testRoots) FulcioCertificateAuthorities() []root.CertificateAuthority { return r.cas }

// cosignFixture is a layout image plus Sigstore bundles minted by a local
// test CA. No network, no public Sigstore: the CA lives in this test.
type cosignFixture struct {
	t        *testing.T
	vs       *testRoots
	inter    *x509.Certificate
	interKey *ecdsa.PrivateKey
	// source and sourceRef are the source repository URI and ref of the
	// next leaf certificate. Empty mints a certificate without that extension.
	source    string
	sourceRef string
	dir       string
	digest    string
	manifest  []byte
	receipt   string
}

func newCosignFixture(t *testing.T) *cosignFixture {
	t.Helper()
	rootCert, rootKey, err := ca.GenerateRootCa()
	if err != nil {
		t.Fatal(err)
	}
	inter, interKey, err := ca.GenerateFulcioIntermediate(rootCert, rootKey)
	if err != nil {
		t.Fatal(err)
	}
	vs := &testRoots{cas: []root.CertificateAuthority{&root.FulcioCertificateAuthority{
		Root:                rootCert,
		Intermediates:       []*x509.Certificate{inter},
		ValidityPeriodStart: time.Now().Add(-time.Hour),
		ValidityPeriodEnd:   time.Now().Add(time.Hour),
	}}}
	raw := SyntheticMedium(1<<20+12345, 3)
	receiptSum := sha256.Sum256([]byte("qualification receipt"))
	receipt := "sha256:" + hex.EncodeToString(receiptSum[:])
	dir := t.TempDir()
	if _, err := BuildLayout(dir, bytes.NewReader(raw), BuildOptions{
		ChunkSize: 1 << 20, RefName: "t",
		Annotations: map[string]string{ReceiptAnnotation: receipt},
	}); err != nil {
		t.Fatal(err)
	}
	p, err := Load(context.Background(), &LayoutSource{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	return &cosignFixture{t: t, vs: vs, inter: inter, interKey: interKey,
		source: cosignTestSource, sourceRef: cosignTestSourceRef,
		dir: dir, digest: p.Digest, manifest: p.manifestRaw, receipt: receipt}
}

// sigBundle returns a message-signature bundle JSON over artifact.
func (f *cosignFixture) sigBundle(t *testing.T, identity, issuer string, artifact []byte) []byte {
	t.Helper()
	leaf, key := f.leaf(t, identity, issuer)
	sum := sha256.Sum256(artifact)
	sig, err := ecdsa.SignASN1(rand.Reader, key, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	pb := &protobundle.Bundle{
		MediaType:            "application/vnd.dev.sigstore.bundle.v0.3+json",
		VerificationMaterial: f.material(leaf),
		Content: &protobundle.Bundle_MessageSignature{
			MessageSignature: &common.MessageSignature{
				MessageDigest: &common.HashOutput{Algorithm: common.HashAlgorithm_SHA2_256, Digest: sum[:]},
				Signature:     sig,
			},
		},
	}
	return f.marshal(t, pb)
}

// attBundle returns a DSSE receipt-attestation bundle JSON over artifact.
func (f *cosignFixture) attBundle(t *testing.T, identity, issuer string, artifact []byte) []byte {
	return f.attBundleWithPredicate(t, identity, issuer, artifact, ReceiptPredicateType, f.receipt)
}

func (f *cosignFixture) attBundleWithPredicate(t *testing.T, identity, issuer string, artifact []byte, predicateType, receipt string) []byte {
	t.Helper()
	leaf, key := f.leaf(t, identity, issuer)
	sum := sha256.Sum256(artifact)
	st, _ := json.Marshal(map[string]any{
		"_type":         "https://in-toto.io/Statement/v0.1",
		"predicateType": predicateType,
		"subject": []map[string]any{{
			"name":   cosignTestRef,
			"digest": map[string]string{"sha256": hex.EncodeToString(sum[:])},
		}},
		"predicate": map[string]string{"receiptDigest": receipt},
	})
	const payloadType = "application/vnd.in-toto+json"
	h := sha256.Sum256(dsse.PAE(payloadType, st))
	sig, err := ecdsa.SignASN1(rand.Reader, key, h[:])
	if err != nil {
		t.Fatal(err)
	}
	pb := &protobundle.Bundle{
		MediaType:            "application/vnd.dev.sigstore.bundle.v0.3+json",
		VerificationMaterial: f.material(leaf),
		Content: &protobundle.Bundle_DsseEnvelope{
			DsseEnvelope: &protodsse.Envelope{
				PayloadType: payloadType,
				Payload:     st,
				Signatures:  []*protodsse.Signature{{Sig: sig}},
			},
		},
	}
	return f.marshal(t, pb)
}

// leaf mints a certificate as Fulcio does for a GitHub Actions run: the
// identity is a URI name, and the issuer, the repository of the run
// (f.source) and its ref (f.sourceRef) are extensions.
func (f *cosignFixture) leaf(t *testing.T, identity, issuer string) ([]byte, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	san, err := url.Parse(identity)
	if err != nil {
		t.Fatal(err)
	}
	var exts []pkix.Extension
	for _, e := range []struct {
		id    asn1.ObjectIdentifier
		value string
	}{
		{certificate.OIDIssuerV2, issuer},
		{certificate.OIDSourceRepositoryURI, f.source},
		{certificate.OIDSourceRepositoryRef, f.sourceRef},
	} {
		if e.value == "" {
			continue
		}
		val, err := asn1.MarshalWithParams(e.value, "utf8")
		if err != nil {
			t.Fatal(err)
		}
		exts = append(exts, pkix.Extension{Id: e.id, Value: val})
	}
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber:    big.NewInt(2),
		URIs:            []*url.URL{san},
		NotBefore:       time.Now().Add(-time.Minute),
		NotAfter:        time.Now().Add(10 * time.Minute),
		KeyUsage:        x509.KeyUsageDigitalSignature,
		ExtKeyUsage:     []x509.ExtKeyUsage{x509.ExtKeyUsageCodeSigning},
		ExtraExtensions: exts,
	}, f.inter, &key.PublicKey, f.interKey)
	if err != nil {
		t.Fatal(err)
	}
	return der, key
}

func (f *cosignFixture) material(leafDER []byte) *protobundle.VerificationMaterial {
	return &protobundle.VerificationMaterial{
		Content: &protobundle.VerificationMaterial_Certificate{
			Certificate: &common.X509Certificate{RawBytes: leafDER},
		},
	}
}

func (f *cosignFixture) marshal(t *testing.T, pb *protobundle.Bundle) []byte {
	t.Helper()
	out, err := protojson.Marshal(pb)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

var errNoTestBundle = errorsNew("no bundle for digest")

type testBundleErr struct{ s string }

func (e testBundleErr) Error() string { return e.s }

func errorsNew(s string) error { return testBundleErr{s} }

func (f *cosignFixture) verifier(sig, att []byte) *CosignVerifier {
	f.t.Helper()
	strict := func(want []byte) func(context.Context, string, string) ([]byte, error) {
		return func(_ context.Context, _, digest string) ([]byte, error) {
			if digest != f.digest {
				return nil, errNoTestBundle
			}
			return want, nil
		}
	}
	return &CosignVerifier{
		Roots:            f.vs,
		IdentityRegexp:   regexp.MustCompile(`^https://github\.com/tuna-os/`),
		Issuer:           cosignTestIssuer,
		SourceRepository: cosignTestSource,
		SourceRef:        cosignTestSourceRef,
		FetchSignature:   strict(sig),
		FetchAttestation: strict(att),
		// The fixture bundles carry no log entries or timestamps; the
		// local CA chain is checked against the current time instead.
		VerifierOptions: []verify.VerifierOption{verify.WithCurrentTime()},
	}
}

func TestCosignAcceptsGoodImage(t *testing.T) {
	f := newCosignFixture(t)
	v := f.verifier(
		f.sigBundle(t, cosignTestIdentity, cosignTestIssuer, f.manifest),
		f.attBundle(t, cosignTestIdentity, cosignTestIssuer, f.manifest),
	)
	if err := v.Verify(context.Background(), cosignTestRef, f.digest, f.manifest); err != nil {
		t.Fatal(err)
	}
}

// The certificate identity names the workflow file that holds the signing
// job. A reusable workflow gives that same identity to a run of every
// repository and branch that calls it, so only the source repository and ref
// in the certificate tell such a run from a run of the project on main.
func TestCosignRejectsARunOfAnotherRepository(t *testing.T) {
	const identity = "https://github.com/tuna-os/tunaOS/.github/workflows/image-installer.yml@refs/heads/main"
	for name, run := range map[string][2]string{
		"a repository of another owner":  {"https://github.com/someone-else/caller", cosignTestSourceRef},
		"another repository of the org":  {"https://github.com/tuna-os/other", cosignTestSourceRef},
		"no source repository extension": {"", cosignTestSourceRef},
		"another branch of the project":  {cosignTestSource, "refs/heads/feature"},
		"no source ref extension":        {cosignTestSource, ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := newCosignFixture(t)
			f.source, f.sourceRef = run[0], run[1]
			v := f.verifier(
				f.sigBundle(t, identity, cosignTestIssuer, f.manifest),
				f.attBundle(t, identity, cosignTestIssuer, f.manifest),
			)
			v.IdentityRegexp = regexp.MustCompile(DefaultIdentityRegexp)
			err := v.Verify(context.Background(), cosignTestRef, f.digest, f.manifest)
			if err == nil || !strings.Contains(err.Error(), "signature") {
				t.Fatalf("Verify = %v, want the signature refused", err)
			}
		})
	}
	t.Run("the attestation alone comes from another repository", func(t *testing.T) {
		f := newCosignFixture(t)
		sig := f.sigBundle(t, identity, cosignTestIssuer, f.manifest)
		f.source = "https://github.com/someone-else/caller"
		att := f.attBundle(t, identity, cosignTestIssuer, f.manifest)
		v := f.verifier(sig, att)
		v.IdentityRegexp = regexp.MustCompile(DefaultIdentityRegexp)
		err := v.Verify(context.Background(), cosignTestRef, f.digest, f.manifest)
		if err == nil || !strings.Contains(err.Error(), "attestation") {
			t.Fatalf("Verify = %v, want the attestation refused", err)
		}
	})
}

func TestCosignRejects(t *testing.T) {
	type setup struct {
		name     string
		sigIdent string
		sigIssue string
		attIssue func(f *cosignFixture) []byte
		manifest func(f *cosignFixture) []byte
		want     string
	}
	goodAtt := func(ident, issue string) func(*cosignFixture) []byte {
		return func(f *cosignFixture) []byte { return f.attBundle(f.t, ident, issue, f.manifest) }
	}
	cases := []setup{
		{"wrong SAN",
			"https://evil.example/workflows/x.yml@main", cosignTestIssuer,
			goodAtt("https://evil.example/workflows/x.yml@main", cosignTestIssuer),
			nil, "signature"},
		{"wrong issuer",
			cosignTestIdentity, "https://evil.example",
			goodAtt(cosignTestIdentity, "https://evil.example"),
			nil, "signature"},
		{"tampered signature",
			cosignTestIdentity, cosignTestIssuer,
			goodAtt(cosignTestIdentity, cosignTestIssuer),
			nil, "signature"},
		{"tampered manifest annotation",
			cosignTestIdentity, cosignTestIssuer,
			goodAtt(cosignTestIdentity, cosignTestIssuer),
			func(f *cosignFixture) []byte {
				bad := append([]byte(nil), f.manifest...)
				i := bytes.Index(bad, []byte(f.receipt))
				bad[i] ^= 0xff
				return bad
			}, "receipt mismatch"},
		{"receipt mismatch",
			cosignTestIdentity, cosignTestIssuer,
			func(f *cosignFixture) []byte {
				return f.attBundleWithPredicate(f.t, cosignTestIdentity, cosignTestIssuer, f.manifest, ReceiptPredicateType, "sha256:"+strings.Repeat("0", 64))
			},
			nil, "receipt mismatch"},
		{"missing annotation",
			cosignTestIdentity, cosignTestIssuer,
			goodAtt(cosignTestIdentity, cosignTestIssuer),
			func(f *cosignFixture) []byte {
				return bytes.Replace(append([]byte(nil), f.manifest...), []byte(ReceiptAnnotation), []byte("org.tunaos.other"), 1)
			}, "no " + ReceiptAnnotation},
		{"attestation for other digest",
			cosignTestIdentity, cosignTestIssuer,
			func(f *cosignFixture) []byte {
				other := sha256.Sum256([]byte("something else"))
				return f.attBundle(f.t, cosignTestIdentity, cosignTestIssuer, other[:])
			},
			nil, "attestation"},
		{"wrong predicate type",
			cosignTestIdentity, cosignTestIssuer,
			func(f *cosignFixture) []byte {
				return f.attBundleWithPredicate(f.t, cosignTestIdentity, cosignTestIssuer, f.manifest, "https://example.com/other", f.receipt)
			},
			nil, "predicate type"},
		{"wrong attestation identity",
			cosignTestIdentity, cosignTestIssuer,
			goodAtt("https://evil.example/workflows/x.yml@main", cosignTestIssuer),
			nil, "attestation"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newCosignFixture(t)
			sig := f.sigBundle(t, c.sigIdent, c.sigIssue, f.manifest)
			if c.name == "tampered signature" {
				sig[len(sig)-10] ^= 0xff
			}
			manifest := f.manifest
			if c.manifest != nil {
				manifest = c.manifest(f)
			}
			v := f.verifier(sig, c.attIssue(f))
			if err := v.Verify(context.Background(), cosignTestRef, f.digest, manifest); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Verify = %v, want error containing %q", err, c.want)
			}
		})
	}
}

func TestCosignRefusesWithoutConfig(t *testing.T) {
	f := newCosignFixture(t)
	build := func() *CosignVerifier {
		return f.verifier(
			f.sigBundle(t, cosignTestIdentity, cosignTestIssuer, f.manifest),
			f.attBundle(t, cosignTestIdentity, cosignTestIssuer, f.manifest),
		)
	}
	t.Run("no roots", func(t *testing.T) {
		v := build()
		v.Roots = nil
		if err := v.Verify(context.Background(), cosignTestRef, f.digest, f.manifest); err == nil || !strings.Contains(err.Error(), "trust root") {
			t.Fatalf("Verify = %v, want trust root error", err)
		}
	})
	t.Run("no identity", func(t *testing.T) {
		v := build()
		v.IdentityRegexp = nil
		if err := v.Verify(context.Background(), cosignTestRef, f.digest, f.manifest); err == nil || !strings.Contains(err.Error(), "identity") {
			t.Fatalf("Verify = %v, want identity error", err)
		}
	})
	t.Run("no source repository", func(t *testing.T) {
		v := build()
		v.SourceRepository = ""
		if err := v.Verify(context.Background(), cosignTestRef, f.digest, f.manifest); err == nil || !strings.Contains(err.Error(), "source repository") {
			t.Fatalf("Verify = %v, want source repository error", err)
		}
	})
	t.Run("no source ref", func(t *testing.T) {
		v := build()
		v.SourceRef = ""
		if err := v.Verify(context.Background(), cosignTestRef, f.digest, f.manifest); err == nil || !strings.Contains(err.Error(), "source repository") {
			t.Fatalf("Verify = %v, want source repository and ref error", err)
		}
	})
	t.Run("no transport", func(t *testing.T) {
		v := build()
		v.FetchSignature = nil
		if err := v.Verify(context.Background(), cosignTestRef, f.digest, f.manifest); err == nil || !strings.Contains(err.Error(), "transport") {
			t.Fatalf("Verify = %v, want transport error", err)
		}
	})
	t.Run("bad subject", func(t *testing.T) {
		v := build()
		if err := v.Verify(context.Background(), cosignTestRef, "nonsense", f.manifest); err == nil || !strings.Contains(err.Error(), "not a sha256 digest") {
			t.Fatalf("Verify = %v, want digest error", err)
		}
	})
	t.Run("missing bundle", func(t *testing.T) {
		v := build()
		if err := v.Verify(context.Background(), cosignTestRef, "sha256:"+strings.Repeat("f", 64), f.manifest); err == nil || !strings.Contains(err.Error(), "no bundle") {
			t.Fatalf("Verify = %v, want bundle error", err)
		}
	})
}

func TestCosignProductionDefaultsRejectLoglessFixture(t *testing.T) {
	f := newCosignFixture(t)
	v := f.verifier(
		f.sigBundle(t, cosignTestIdentity, cosignTestIssuer, f.manifest),
		f.attBundle(t, cosignTestIdentity, cosignTestIssuer, f.manifest),
	)
	v.VerifierOptions = nil
	err := v.Verify(context.Background(), cosignTestRef, f.digest, f.manifest)
	if err == nil {
		t.Fatal("production defaults accepted a bundle with no transparency log entries; the default must stay fail-closed")
	}
	t.Logf("production defaults reject the logless fixture: %v", err)
}

// The production defaults must check the certificate transparency log. The
// test CA of sigstore-go signs with a transparency-log entry and a timestamp,
// and its certificates carry no signed certificate timestamp. So its bundle
// passes the log and timestamp checks, and only the certificate transparency
// check can refuse it.
func TestCosignProductionDefaultsRequireCertificateTransparency(t *testing.T) {
	vs, err := ca.NewVirtualSigstore()
	if err != nil {
		t.Fatal(err)
	}
	artifact := []byte("installer manifest")
	entity, err := vs.Sign(cosignTestIdentity, cosignTestIssuer, artifact)
	if err != nil {
		t.Fatal(err)
	}
	policy := verify.NewPolicy(verify.WithArtifact(bytes.NewReader(artifact)), verify.WithoutIdentitiesUnsafe())

	control, err := verify.NewVerifier(vs, verify.WithTransparencyLog(1), verify.WithObserverTimestamps(1))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := control.Verify(entity, policy); err != nil {
		t.Fatalf("the fixture must pass the log and timestamp checks, or this test proves nothing: %v", err)
	}

	production, err := verify.NewVerifier(vs, (&CosignVerifier{}).options()...)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := production.Verify(entity, policy); err == nil {
		t.Fatal("production defaults accepted a certificate with no signed certificate timestamp")
	}
}

func TestLayoutBundlesRoundTrip(t *testing.T) {
	f := newCosignFixture(t)
	sig := f.sigBundle(t, cosignTestIdentity, cosignTestIssuer, f.manifest)
	att := f.attBundle(t, cosignTestIdentity, cosignTestIssuer, f.manifest)
	hexPart := strings.TrimPrefix(f.digest, "sha256:")
	for name, b := range map[string][]byte{
		hexPart + ".sigstore.json":             sig,
		hexPart + ".attestation.sigstore.json": att,
	} {
		if err := os.WriteFile(filepath.Join(f.dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fetchSig, fetchAtt := LayoutBundles(f.dir)
	v := f.verifier(nil, nil)
	v.FetchSignature, v.FetchAttestation = fetchSig, fetchAtt
	if err := v.Verify(context.Background(), cosignTestRef, f.digest, f.manifest); err != nil {
		t.Fatal(err)
	}
	if _, err := fetchSig(context.Background(), "", "sha256:"+strings.Repeat("f", 64)); err == nil {
		t.Fatal("unknown digest unexpectedly resolved a sidecar")
	}
}

func TestClassifyBundle(t *testing.T) {
	f := newCosignFixture(t)
	sig := f.sigBundle(t, cosignTestIdentity, cosignTestIssuer, f.manifest)
	att := f.attBundle(t, cosignTestIdentity, cosignTestIssuer, f.manifest)
	if ok, _ := classifyBundle(sig, "signature"); !ok {
		t.Fatal("signature bundle not classified as signature")
	}
	if ok, _ := classifyBundle(att, "attestation"); !ok {
		t.Fatal("attestation bundle not classified as attestation")
	}
	if ok, _ := classifyBundle(sig, "attestation"); ok {
		t.Fatal("signature bundle classified as attestation")
	}
	if ok, _ := classifyBundle(att, "signature"); ok {
		t.Fatal("attestation bundle classified as signature")
	}
	if ok, err := classifyBundle([]byte("not json"), "signature"); ok || err == nil {
		t.Fatal("garbage classified without error")
	}
}
