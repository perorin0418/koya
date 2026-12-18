package infrastructure

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// logActual は、判定に使う実際の値を「実際: <項目>=<値>」の行で出す（sdh が受領証に合格の根拠として残す）。
// 長いときは、長さ・SHA-256・先頭だけにする。
func logActual(t *testing.T, label string, v any) {
	t.Helper()
	// 改行を含む値は複数行にする（長くても縮めない。受領証に残る長さは sdh が切る）
	if m, ok := actualMulti(v); ok {
		t.Logf("実際: %s=%s", label, m)
		return
	}
	var s string
	switch x := v.(type) {
	case string:
		s = fmt.Sprintf("%q", x)
	case error:
		s = fmt.Sprintf("%q", x.Error())
	case []string:
		s = fmt.Sprintf("%q", x)
	default:
		s = fmt.Sprintf("%#v", v)
	}
	if len(s) > 600 {
		sum := sha256.Sum256([]byte(s))
		head := []rune(s)
		if len(head) > 200 {
			head = head[:200]
		}
		s = fmt.Sprintf("（長さ %d バイト、sha256 %x、先頭 %s…）", len(s), sum[:8], string(head))
	}
	t.Logf("実際: %s=%s", label, s)
}

func TestAC_0010_10_ReadPasswordLine(t *testing.T) {
	for in, want := range map[string]string{"pw\r\n": "pw", "pw\r\r\n": "pw", "pw": "pw"} {
		got, err := ReadPasswordLine(strings.NewReader(in), nil)
		logActual(t, "読んだパスワード", got)
		logActual(t, "エラー", err)
		if got != want || err != nil {
			t.Fatal(in, got, err)
		}
	}
	_, err := ReadPasswordLine(strings.NewReader(""), nil)
	logActual(t, "エラー", err)
	if err == nil || err.Error() != "EOF" {
		t.Fatal(err)
	}
}

type fakeConsole struct {
	mode  uint32
	sets  []uint32
	fails map[int]error
}

func (c *fakeConsole) Mode() (uint32, error) { return c.mode, nil }
func (c *fakeConsole) SetMode(m uint32) error {
	c.sets = append(c.sets, m)
	return c.fails[len(c.sets)]
}

// AC-0010-17：コンソールの表示を外して読み、元に戻す（Windows の API は差し替える）。
func TestAC_0010_17_ConsoleEcho(t *testing.T) {
	c := &fakeConsole{mode: 0x01F7}
	got, err := ReadPasswordLine(strings.NewReader("pw\r\n"), c)
	logActual(t, "読んだパスワード", got)
	logActual(t, "エラー", err)
	logActual(t, "コンソールに設定したモード", c.sets)
	if got != "pw" || err != nil || !reflect.DeepEqual(c.sets, []uint32{0x01F3, 0x01F7}) {
		t.Fatal(got, err, c.sets)
	}
	c = &fakeConsole{mode: 0x01F7, fails: map[int]error{1: errors.New("アクセスが拒否されました。")}}
	r := strings.NewReader("pw\r\n")
	_, err = ReadPasswordLine(r, c)
	logActual(t, "エラー", err)
	logActual(t, "コンソールに設定したモード", c.sets)
	logActual(t, "読み残したバイト数", r.Len())
	if err == nil || !strings.HasPrefix(err.Error(), "アクセスが拒否されました。") || len(c.sets) != 1 || r.Len() != 4 {
		t.Fatal(err, c.sets)
	}
	c = &fakeConsole{mode: 0x01F7, fails: map[int]error{2: errors.New("x")}}
	got, err = ReadPasswordLine(strings.NewReader("pw\r\n"), c)
	logActual(t, "読んだパスワード", got)
	logActual(t, "エラー", err)
	if got != "pw" || err != nil {
		t.Fatal(got, err)
	}
}
