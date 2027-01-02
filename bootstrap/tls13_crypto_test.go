package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTls13CryptoPrimitivesRfcVectorsWinLinuxAndArm64(t *testing.T) {
	src := `import std.crypto.ct { ct_zero, ct_eq, ct_is_zero, ct_select_u8, ct_select_u64, ct_nonzero_u64 }
import std.crypto.sha512 { sha512_digest }
import std.crypto.poly1305 { poly1305_mac, chacha20_poly1305_seal, chacha20_poly1305_open }
import std.crypto.hkdf { hkdf_extract_sha256, hkdf_expand_sha256, tls13_hkdf_expand_label }
import std.crypto.x25519 { x25519, x25519_basepoint }
import std.crypto.ed25519 { ed25519_public_key, ed25519_sign, ed25519_verify, sc_reduce64 }
import std.net.tls13.record { tls_rec_strip_padding_ct }

fn hex_val(c: u8) -> u8 {
    if c >= b'0' and c <= b'9' { return c - b'0' }
    if c >= b'a' and c <= b'f' { return c - b'a' + 10 }
    if c >= b'A' and c <= b'F' { return c - b'A' + 10 }
    return 0
}

fn eq_hex(buf: *u8, n: usize, want: [u8]) -> bool {
    if want.len != n * 2 { return false }
    var i: usize = 0
    unsafe {
        while i < n {
            let b = (hex_val(want[i * 2]) << 4) | hex_val(want[i * 2 + 1])
            if buf[i] != b { return false }
            i += 1
        }
    }
    return true
}

fn load_hex(want: [u8], dst: *mut u8, n: usize) {
    var i: usize = 0
    unsafe {
        while i < n {
            dst[i] = (hex_val(want[i * 2]) << 4) | hex_val(want[i * 2 + 1])
            i += 1
        }
    }
}

fn main() -> i32 {
    // 1. FIPS 180-4 SHA-512 vectors (empty, "abc", 112-byte multi-block)
    var h64: [u8; 64] = [0; 64]
    sha512_digest("", (&h64[0]) as *mut u8)
    if not eq_hex((&h64[0]) as *u8, 64, "cf83e1357eefb8bdf1542850d66d8007d620e4050b5715dc83f4a921d36ce9ce47d0d13c5d85f2b0ff8318d2877eec2f63b931bd47417a81a538327af927da3e") { return 1 }
    sha512_digest("abc", (&h64[0]) as *mut u8)
    if not eq_hex((&h64[0]) as *u8, 64, "ddaf35a193617abacc417349ae20413112e6fa4e89a97ea20a9eeee64b55d39a2192992a274fc1a836ba3c23a3feebbd454d4423643ce80e2a9ac94fa54ca49f") { return 2 }
    sha512_digest("abcdefghbcdefghicdefghijdefghijkefghijklfghijklmghijklmnhijklmnoijklmnopjklmnopqklmnopqrlmnopqrsmnopqrstnopqrstu", (&h64[0]) as *mut u8)
    if not eq_hex((&h64[0]) as *u8, 64, "8e959b75dae313da8cf4f72814fc143f8f7779c6eb9f7fa17299aeadb6889018501d289e4900f7e4331b99dec4b5433ac7d329eeb6dd26545e96e55b874be909") { return 3 }

    // 2. RFC 8439 Section 2.5.2 Poly1305 one-time authenticator
    var pkey: [u8; 32] = [0; 32]
    load_hex("85d6be7857556d337f4452fe42d506a80103808afb0db2fd4abff6af4149f51b", (&pkey[0]) as *mut u8, 32)
    var ptag: [u8; 16] = [0; 16]
    poly1305_mac((&pkey[0]) as *u8, "Cryptographic Forum Research Group", (&ptag[0]) as *mut u8)
    if not eq_hex((&ptag[0]) as *u8, 16, "a8061dc1305136c6c22b8baf0c0127a9") { return 4 }

    // 3. RFC 8439 Section 2.8.2 ChaCha20-Poly1305 AEAD seal, open, and tamper rejection
    var akey: [u8; 32] = [0; 32]
    var anonce: [u8; 12] = [0; 12]
    var aad: [u8; 12] = [0; 12]
    load_hex("808182838485868788898a8b8c8d8e8f909192939495969798999a9b9c9d9e9f", (&akey[0]) as *mut u8, 32)
    load_hex("070000004041424344454647", (&anonce[0]) as *mut u8, 12)
    load_hex("50515253c0c1c2c3c4c5c6c7", (&aad[0]) as *mut u8, 12)
    let msg = "Ladies and Gentlemen of the class of '99: If I could offer you only one tip for the future, sunscreen would be it."
    var ct: [u8; 128] = [0; 128]
    var pt: [u8; 128] = [0; 128]
    var tag: [u8; 16] = [0; 16]
    chacha20_poly1305_seal((&akey[0]) as *u8, (&anonce[0]) as *u8, (&aad[0]) as *u8, 12, msg.ptr, msg.len, (&ct[0]) as *mut u8, (&tag[0]) as *mut u8)
    if not eq_hex((&tag[0]) as *u8, 16, "1ae10b594f09e26a7e902ecbd0600691") { return 5 }
    if not eq_hex((&ct[0]) as *u8, 16, "d31a8d34648e60db7b86afbc53ef7ec2") { return 6 }
    if not chacha20_poly1305_open((&akey[0]) as *u8, (&anonce[0]) as *u8, (&aad[0]) as *u8, 12, (&ct[0]) as *u8, msg.len, (&tag[0]) as *u8, (&pt[0]) as *mut u8) { return 7 }
    var i: usize = 0
    while i < msg.len { if pt[i] != msg[i] { return 8 }; i += 1 }
    // Flip 1 bit in tag, ct, aad
    tag[0] = tag[0] ^ 1
    if chacha20_poly1305_open((&akey[0]) as *u8, (&anonce[0]) as *u8, (&aad[0]) as *u8, 12, (&ct[0]) as *u8, msg.len, (&tag[0]) as *u8, (&pt[0]) as *mut u8) { return 9 }
    tag[0] = tag[0] ^ 1
    ct[5] = ct[5] ^ 0x80
    if chacha20_poly1305_open((&akey[0]) as *u8, (&anonce[0]) as *u8, (&aad[0]) as *u8, 12, (&ct[0]) as *u8, msg.len, (&tag[0]) as *u8, (&pt[0]) as *mut u8) { return 10 }
    ct[5] = ct[5] ^ 0x80
    aad[0] = aad[0] ^ 1
    if chacha20_poly1305_open((&akey[0]) as *u8, (&anonce[0]) as *u8, (&aad[0]) as *u8, 12, (&ct[0]) as *u8, msg.len, (&tag[0]) as *u8, (&pt[0]) as *mut u8) { return 11 }
    // Empty plaintext AEAD seal/open
    aad[0] = aad[0] ^ 1
    chacha20_poly1305_seal((&akey[0]) as *u8, (&anonce[0]) as *u8, (&aad[0]) as *u8, 12, (&pt[0]) as *u8, 0, (&ct[0]) as *mut u8, (&tag[0]) as *mut u8)
    if not chacha20_poly1305_open((&akey[0]) as *u8, (&anonce[0]) as *u8, (&aad[0]) as *u8, 12, (&ct[0]) as *u8, 0, (&tag[0]) as *u8, (&pt[0]) as *mut u8) { return 12 }

    // 4. RFC 5869 TC1 HKDF-SHA-256 + RFC 8446 HKDF-Expand-Label
    var ikm: [u8; 22] = [0x0b; 22]
    var salt: [u8; 13] = [0; 13]
    var info: [u8; 10] = [0; 10]
    i = 0; while i < 13 { salt[i] = u8(i); i += 1 }
    i = 0; while i < 10 { info[i] = u8(0xf0 + i); i += 1 }
    var prk: [u8; 32] = [0; 32]
    hkdf_extract_sha256(unsafe { make_slice((&salt[0]) as *u8, 13) }, unsafe { make_slice((&ikm[0]) as *u8, 22) }, (&prk[0]) as *mut u8)
    if not eq_hex((&prk[0]) as *u8, 32, "077709362c2e32df0ddc3f0dc47bba6390b6c73bb50f9c3122ec844ad7c2b3e5") { return 13 }
    var okm: [u8; 42] = [0; 42]
    hkdf_expand_sha256((&prk[0]) as *u8, unsafe { make_slice((&info[0]) as *u8, 10) }, (&okm[0]) as *mut u8, 42)
    if not eq_hex((&okm[0]) as *u8, 42, "3cb25f25faacd57a90434f64d0362f2a2d2d0a90cf1a5a4c5db02d56ecc4c5bf34007208d5b887185865") { return 14 }
    var key16: [u8; 16] = [0; 16]
    tls13_hkdf_expand_label((&prk[0]) as *u8, "key", "", (&key16[0]) as *mut u8, 16)
    if not eq_hex((&key16[0]) as *u8, 16, "f65b14c6c59da73761cd419e39d9da33") { return 15 }

    // 5. RFC 7748 X25519 (vector 1, 1-iter, 1000-iter, Alice-Bob DH)
    var xk1: [u8; 32] = [0; 32]
    var xu1: [u8; 32] = [0; 32]
    var xout: [u8; 32] = [0; 32]
    load_hex("a546e36bf0527c9d3b16154b82465edd62144c0ac1fc5a18506a2244ba449ac4", (&xk1[0]) as *mut u8, 32)
    load_hex("e6db6867583030db3594c1a424b15f7c726624ec26b3353b10a903a6d0ab1c4c", (&xu1[0]) as *mut u8, 32)
    x25519((&xk1[0]) as *u8, (&xu1[0]) as *u8, (&xout[0]) as *mut u8)
    if not eq_hex((&xout[0]) as *u8, 32, "c3da55379de9c6908e94ea4df28d084f32eccf03491c71f754b4075577a28552") { return 16 }

    var k_it: [u8; 32] = [0; 32]
    var u_it: [u8; 32] = [0; 32]
    k_it[0] = 9; u_it[0] = 9
    var it: i32 = 0
    while it < 1000 {
        x25519((&k_it[0]) as *u8, (&u_it[0]) as *u8, (&xout[0]) as *mut u8)
        if it == 0 {
            if not eq_hex((&xout[0]) as *u8, 32, "422c8e7a6227d7bca1350b3e2bb7279f7897b87bb6854b783c60e80311ae3079") { return 17 }
        }
        var j: usize = 0
        while j < 32 { u_it[j] = k_it[j]; k_it[j] = xout[j]; j += 1 }
        it += 1
    }
    if not eq_hex((&k_it[0]) as *u8, 32, "684cf59ba83309552800ef566f2f4d3c1c3887c49360e3875f2eb94d99532c51") { return 18 }

    var ask: [u8; 32] = [0; 32]
    var bsk: [u8; 32] = [0; 32]
    var apk: [u8; 32] = [0; 32]
    var bpk: [u8; 32] = [0; 32]
    var ss1: [u8; 32] = [0; 32]
    var ss2: [u8; 32] = [0; 32]
    load_hex("77076d0a7318a57d3c16c17251b26645df4c2f87ebc0992ab177fba51db92c2a", (&ask[0]) as *mut u8, 32)
    load_hex("5dab087e624a8a4b79e17f8b83800ee66f3bb1292618b6fd1c2f8b27ff88e0eb", (&bsk[0]) as *mut u8, 32)
    x25519_basepoint((&ask[0]) as *u8, (&apk[0]) as *mut u8)
    x25519_basepoint((&bsk[0]) as *u8, (&bpk[0]) as *mut u8)
    x25519((&ask[0]) as *u8, (&bpk[0]) as *u8, (&ss1[0]) as *mut u8)
    x25519((&bsk[0]) as *u8, (&apk[0]) as *u8, (&ss2[0]) as *mut u8)
    i = 0; while i < 32 { if ss1[i] != ss2[i] { return 19 }; i += 1 }

    // 6. RFC 8032 Section 7.1 Ed25519 TEST 1 (empty msg) & TEST 2 (0x72) + tamper rejection
    var seed1: [u8; 32] = [0; 32]
    var pub1: [u8; 32] = [0; 32]
    var sig1: [u8; 64] = [0; 64]
    load_hex("9d61b19deffd5a60ba844af492ec2cc44449c5697b326919703bac031cae7f60", (&seed1[0]) as *mut u8, 32)
    ed25519_public_key((&seed1[0]) as *u8, (&pub1[0]) as *mut u8)
    if not eq_hex((&pub1[0]) as *u8, 32, "d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a") { return 20 }
    ed25519_sign((&seed1[0]) as *u8, "", (&sig1[0]) as *mut u8)
    if not eq_hex((&sig1[0]) as *u8, 64, "e5564300c360ac729086e2cc806e828a84877f1eb8e5d974d873e065224901555fb8821590a33bacc61e39701cf9b46bd25bf5f0595bbe24655141438e7a100b") { return 21 }
    if not ed25519_verify((&pub1[0]) as *u8, "", (&sig1[0]) as *u8) { return 22 }
    sig1[0] = sig1[0] ^ 1
    if ed25519_verify((&pub1[0]) as *u8, "", (&sig1[0]) as *u8) { return 23 }
    sig1[0] = sig1[0] ^ 1
    if ed25519_verify((&pub1[0]) as *u8, "x", (&sig1[0]) as *u8) { return 24 }

    var seed2: [u8; 32] = [0; 32]
    var pub2: [u8; 32] = [0; 32]
    var sig2: [u8; 64] = [0; 64]
    var m2: [u8; 1] = [0x72]
    load_hex("4ccd089b28ff96da9db6c346ec114e0f5b8a319f35aba624da8cf6ed4fb8a6fb", (&seed2[0]) as *mut u8, 32)
    ed25519_public_key((&seed2[0]) as *u8, (&pub2[0]) as *mut u8)
    if not eq_hex((&pub2[0]) as *u8, 32, "3d4017c3e843895a92b70aa74d1b7ebc9c982ccf2ec4968cc0cd55f12af4660c") { return 25 }
    ed25519_sign((&seed2[0]) as *u8, unsafe { make_slice((&m2[0]) as *u8, 1) }, (&sig2[0]) as *mut u8)
    if not eq_hex((&sig2[0]) as *u8, 64, "92a009a9f0d4cab8720e820b5f642540a2b27b5416503f8fb3762223ebdb69da085ac1e43e15996e458f3613d0f11d8c387b2eaeb4302aeeb00d291612bb0c00") { return 26 }
    if not ed25519_verify((&pub2[0]) as *u8, unsafe { make_slice((&m2[0]) as *u8, 1) }, (&sig2[0]) as *u8) { return 27 }
    // Non-canonical S >= L must be rejected
    var bad_s: [u8; 64] = sig2
    bad_s[63] = 0xFF
    if ed25519_verify((&pub2[0]) as *u8, unsafe { make_slice((&m2[0]) as *u8, 1) }, (&bad_s[0]) as *u8) { return 28 }

    // 7. Constant-time helper primitives (std.crypto.ct)
    var za: [u8; 32] = [0xA5; 32]
    var zb: [u8; 32] = [0xA5; 32]
    if not ct_eq((&za[0]) as *u8, (&zb[0]) as *u8, 32) { return 29 }
    zb[31] = 0xA4
    if ct_eq((&za[0]) as *u8, (&zb[0]) as *u8, 32) { return 30 }
    if ct_is_zero((&za[0]) as *u8, 32) { return 31 }
    ct_zero((&za[0]) as *mut u8, 32)
    if not ct_is_zero((&za[0]) as *u8, 32) { return 32 }
    if ct_select_u8(0x12, 0x34, 0) != 0x12 or ct_select_u8(0x12, 0x34, 1) != 0x34 { return 33 }
    if ct_select_u64(0x1111, 0x2222, 0) != 0x1111 or ct_select_u64(0x1111, 0x2222, 1) != 0x2222 { return 34 }
    if ct_nonzero_u64(0) != 0 or ct_nonzero_u64(1) != 1 or ct_nonzero_u64(0x8000000000000000) != 1 { return 35 }

    // 8. Constant-time sc_reduce64 edge scalars: 0, 1, L-1, L, L+1, 2L-1, 2L, 2^512-1
    var s64: [u8; 64] = [0; 64]
    var r32: [u8; 32] = [0; 32]
    sc_reduce64((&s64[0]) as *u8, (&r32[0]) as *mut u8)
    if not ct_is_zero((&r32[0]) as *u8, 32) { return 36 }
    s64[0] = 1
    sc_reduce64((&s64[0]) as *u8, (&r32[0]) as *mut u8)
    if r32[0] != 1 or not ct_is_zero(unsafe { ((&r32[0]) as usize + 1) as *u8 }, 31) { return 37 }
    load_hex("ecd3f55c1a631258d69cf7a2def9de1400000000000000000000000000000010", (&s64[0]) as *mut u8, 32) // L - 1
    sc_reduce64((&s64[0]) as *u8, (&r32[0]) as *mut u8)
    if not eq_hex((&r32[0]) as *u8, 32, "ecd3f55c1a631258d69cf7a2def9de1400000000000000000000000000000010") { return 38 }
    load_hex("edd3f55c1a631258d69cf7a2def9de1400000000000000000000000000000010", (&s64[0]) as *mut u8, 32) // L -> 0
    sc_reduce64((&s64[0]) as *u8, (&r32[0]) as *mut u8)
    if not ct_is_zero((&r32[0]) as *u8, 32) { return 39 }
    load_hex("eed3f55c1a631258d69cf7a2def9de1400000000000000000000000000000010", (&s64[0]) as *mut u8, 32) // L + 1 -> 1
    sc_reduce64((&s64[0]) as *u8, (&r32[0]) as *mut u8)
    if r32[0] != 1 or not ct_is_zero(unsafe { ((&r32[0]) as usize + 1) as *u8 }, 31) { return 40 }
    load_hex("d9a7ebb934c624b0ac39ef45bdf3bd2900000000000000000000000000000020", (&s64[0]) as *mut u8, 32) // 2L - 1 -> L - 1
    sc_reduce64((&s64[0]) as *u8, (&r32[0]) as *mut u8)
    if not eq_hex((&r32[0]) as *u8, 32, "ecd3f55c1a631258d69cf7a2def9de1400000000000000000000000000000010") { return 41 }
    load_hex("daa7ebb934c624b0ac39ef45bdf3bd2900000000000000000000000000000020", (&s64[0]) as *mut u8, 32) // 2L -> 0
    sc_reduce64((&s64[0]) as *u8, (&r32[0]) as *mut u8)
    if not ct_is_zero((&r32[0]) as *u8, 32) { return 42 }
    // (2^512 - 1) mod L verified independently in Python
    i = 0; while i < 64 { s64[i] = 0xFF; i += 1 }
    sc_reduce64((&s64[0]) as *u8, (&r32[0]) as *mut u8)
    if not eq_hex((&r32[0]) as *u8, 32, "000f9c44e31106a447938568a71b0ed065bef517d273ecce3d9a307c1b419903") { return 43 }

    // 9. Constant-time TLS 1.3 inner record content-type & padding scan
    var padbuf: [u8; 256] = [0; 256]
    var rct: u8 = 0
    var rlen: usize = 0
    if tls_rec_strip_padding_ct((&padbuf[0]) as *u8, 256, inout rct, inout rlen) { return 44 }
    padbuf[0] = 23
    if not tls_rec_strip_padding_ct((&padbuf[0]) as *u8, 1, inout rct, inout rlen) or rct != 23 or rlen != 0 { return 45 }
    if not tls_rec_strip_padding_ct((&padbuf[0]) as *u8, 201, inout rct, inout rlen) or rct != 23 or rlen != 0 { return 46 }
    padbuf[5] = 22
    if not tls_rec_strip_padding_ct((&padbuf[0]) as *u8, 6, inout rct, inout rlen) or rct != 22 or rlen != 5 { return 47 }
    if not tls_rec_strip_padding_ct((&padbuf[0]) as *u8, 7, inout rct, inout rlen) or rct != 22 or rlen != 5 { return 48 }
    if not tls_rec_strip_padding_ct((&padbuf[0]) as *u8, 256, inout rct, inout rlen) or rct != 22 or rlen != 5 { return 49 }

    return 0
}
`
	repoRoot, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	pillc := filepath.Join(os.TempDir(), "pillc_m5c.exe")
	if _, err := os.Stat(pillc); err != nil {
		pillc = buildCompilerBinary(t)
	}
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "tls13_crypto.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}

	// Windows MIR
	winExe := filepath.Join(dir, "tls13_crypto.exe")
	cmd := exec.Command(pillc, "build", srcPath, "-o", winExe)
	cmd.Dir = repoRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("win build failed: %v\n%s", err, out)
	}
	if out, err := exec.Command(winExe).CombinedOutput(); err != nil {
		t.Fatalf("win run failed: %v\n%s", err, out)
	}

	// Windows --check-memory
	chkExe := filepath.Join(dir, "tls13_crypto_chk.exe")
	cmd = exec.Command(pillc, "build", "--check-memory", srcPath, "-o", chkExe)
	cmd.Dir = repoRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("win check-memory build failed: %v\n%s", err, out)
	}
	if out, err := exec.Command(chkExe).CombinedOutput(); err != nil {
		t.Fatalf("win check-memory run failed: %v\n%s", err, out)
	}

	// Linux ELF64
	if wslAvailable() {
		linBin := filepath.Join(dir, "tls13_crypto_lin")
		cmd = exec.Command(pillc, "build", "--target", "linux", srcPath, "-o", linBin)
		cmd.Dir = repoRoot
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("linux build failed: %v\n%s", err, out)
		}
		if rc, out := runLinuxElfResolved(t, linBin); rc != 0 {
			t.Fatalf("linux run failed rc=%d:\n%s", rc, out)
		}
	} else {
		t.Skip("WSL unavailable for Linux/ARM64 TLS 1.3 crypto verification")
	}

	// ARM64 Linux via qemu-aarch64
	if err := exec.Command("wsl", "which", "qemu-aarch64").Run(); err != nil {
		t.Skip("qemu-aarch64 not installed in WSL")
	}
	armBin := filepath.Join(dir, "tls13_crypto_arm64")
	cmd = exec.Command(pillc, "build", "--target=arm64-linux", srcPath, "-o", armBin)
	cmd.Dir = repoRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("arm64 build failed: %v\n%s", err, out)
	}
	wslPathBytes, err := exec.Command("wsl", "wslpath", "-a", strings.ReplaceAll(armBin, "\\", "/")).Output()
	if err != nil {
		t.Fatalf("wslpath failed: %v", err)
	}
	wslBin := strings.TrimSpace(string(wslPathBytes))
	script := `f=$(mktemp)
cp '` + wslBin + `' "$f"
chmod +x "$f"
set +e
qemu-aarch64 "$f"
rc=$?
rm -f "$f"
echo "RC=$rc"
`
	rcmd := exec.Command("wsl", "bash", "-s")
	rcmd.Stdin = strings.NewReader(script)
	out, err := rcmd.CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "RC=0" {
		t.Fatalf("arm64 qemu run failed: err=%v out=%q", err, string(out))
	}
}

// TestTls13CryptoConstantTimeMir statically inspects `pillc mir` output for the constant-time
// crypto/TLS primitives to confirm secret-dependent branches stay eliminated and @noinline ct_zero
// secret-scrubbing calls survive optimization.
func TestTls13CryptoConstantTimeMir(t *testing.T) {
	src := `import std.crypto.ct { ct_zero }
import std.crypto.poly1305 { poly1305_init, poly1305_finish, chacha20_poly1305_open }
import std.crypto.hkdf { hkdf_expand_sha256 }
import std.crypto.x25519 { x25519, fe_zero, fe_cswap, fe_cmov }
import std.crypto.ed25519 { ed25519_public_key, ed25519_sign, sc_reduce64 }
import std.net.tls13.record { tls_rec_strip_padding_ct }

fn main() -> i32 {
    var k: [u8; 32] = [1; 32]
    var n: [u8; 12] = [2; 12]
    var out32: [u8; 32] = [0; 32]
    var out64: [u8; 64] = [0; 64]
    var s64: [u8; 64] = [3; 64]
    var tag: [u8; 16] = [0; 16]
    var a = fe_zero()
    var b = fe_zero()
    fe_cswap(inout a, inout b, 1)
    fe_cmov(inout a, b, 1)
    sc_reduce64((&s64[0]) as *u8, (&out32[0]) as *mut u8)
    x25519((&k[0]) as *u8, (&out32[0]) as *u8, (&out32[0]) as *mut u8)
    ed25519_public_key((&k[0]) as *u8, (&out32[0]) as *mut u8)
    ed25519_sign((&k[0]) as *u8, "abc", (&out64[0]) as *mut u8)
    var ps = poly1305_init((&k[0]) as *u8)
    poly1305_finish(inout ps, (&tag[0]) as *mut u8)
    let _ok = chacha20_poly1305_open((&k[0]) as *u8, (&n[0]) as *u8, (&k[0]) as *u8, 0, (&k[0]) as *u8, 0, (&tag[0]) as *u8, (&out32[0]) as *mut u8)
    hkdf_expand_sha256((&k[0]) as *u8, "info", (&out32[0]) as *mut u8, 32)
    var ct: u8 = 0
    var cl: usize = 0
    let _p = tls_rec_strip_padding_ct((&k[0]) as *u8, 32, inout ct, inout cl)
    return 0
}
`
	repoRoot, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	pillc := filepath.Join(os.TempDir(), "pillc_m5c.exe")
	if _, err := os.Stat(pillc); err != nil {
		pillc = buildCompilerBinary(t)
	}
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "ct_audit.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(pillc, "mir", srcPath)
	cmd.Dir = repoRoot
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("pillc mir failed: %v\n%s", err, out)
	}
	funcs := parseMirFuncs(string(out))
	findFunc := func(suffix string) (string, string) {
		for name, body := range funcs {
			if name == suffix || strings.HasSuffix(name, "$"+suffix) {
				return name, body
			}
		}
		t.Fatalf("function %q not found in MIR dump (got %d funcs)", suffix, len(funcs))
		return "", ""
	}
	countSub := func(body, needle string) int {
		return strings.Count(body, needle)
	}

	// Strictly loop/vectorizer-only branches (zero secret-dependent branches).
	for _, spec := range []struct {
		name      string
		maxCondBr int
	}{
		{"fe_cswap", 5},                 // fixed loop 0..10 + auto-vectorizer trip/alias checks
		{"fe_cmov", 5},                  // fixed loop 0..10 + auto-vectorizer trip/alias checks
		{"sc_ge_l_ct", 1},               // single fixed loop 0..32
		{"sc_csub_l", 1},                // single fixed loop 0..32
		{"tls_rec_strip_padding_ct", 3}, // inner_len == 0 guard + fixed loop + found == 0 guard
		{"sc_reduce64", 9},              // outer 512, shift 32, inlined sc_ge_l_ct 32, sc_csub_l 32, vectorized copy 32
		{"sc_muladd", 4},                // init 32, outer 32, inner 32, fixed carry 64
	} {
		name, body := findFunc(spec.name)
		got := countSub(body, "br_cond ")
		if got > spec.maxCondBr {
			t.Fatalf("%s (%s) has too many br_cond (%d > %d):\n%s", spec.name, name, got, spec.maxCondBr, body)
		}
	}
	// Verify @noinline ct_zero calls survive optimization in secret-handling functions
	for _, fn := range []string{"sc_reduce64", "sc_muladd", "ed25519_public_key", "ed25519_sign", "x25519", "poly1305_finish", "chacha20_poly1305_open", "hkdf_expand_sha256"} {
		name, body := findFunc(fn)
		if !strings.Contains(body, "ct_zero") {
			t.Fatalf("%s (%s) missing ct_zero scrub call in MIR:\n%s", fn, name, body)
		}
	}
}

func parseMirFuncs(mirText string) map[string]string {
	funcs := make(map[string]string)
	var curName string
	var curBuf strings.Builder
	flush := func() {
		if curName != "" {
			funcs[curName] = curBuf.String()
		}
		curBuf.Reset()
	}
	for _, line := range strings.Split(mirText, "\n") {
		if strings.HasPrefix(line, "fn ") {
			flush()
			rest := strings.TrimPrefix(line, "fn ")
			rest = strings.TrimPrefix(rest, "@")
			rest = strings.TrimSuffix(strings.TrimSpace(rest), "{")
			rest = strings.TrimSpace(rest)
			if idx := strings.IndexByte(rest, '('); idx >= 0 {
				curName = strings.TrimSpace(rest[:idx])
			} else {
				curName = rest
			}
		}
		if curName != "" {
			curBuf.WriteString(line)
			curBuf.WriteByte('\n')
		}
	}
	flush()
	return funcs
}
