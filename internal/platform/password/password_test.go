package password

import "testing"

func TestHashVerify(t *testing.T) {
	a := Argon2id{Memory: 1024, Time: 1, Threads: 1}
	h, err := a.Hash("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := a.Verify("correct horse", h); !ok {
		t.Error("must verify")
	}
	if ok, _ := a.Verify("wrong", h); ok {
		t.Error("must not verify")
	}
	if _, err := a.Verify("x", "garbage"); err == nil {
		t.Error("bad format must error")
	}
}
