package infrastructure

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestAC_0010_10_ReadPasswordLine(t *testing.T) {
	for in, want := range map[string]string{"pw\r\n": "pw", "pw\r\r\n": "pw", "pw": "pw"} {
		got, err := ReadPasswordLine(strings.NewReader(in), nil)
		if got != want || err != nil {
			t.Fatal(in, got, err)
		}
	}
	if _, err := ReadPasswordLine(strings.NewReader(""), nil); err == nil || err.Error() != "EOF" {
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
	if got != "pw" || err != nil || !reflect.DeepEqual(c.sets, []uint32{0x01F3, 0x01F7}) {
		t.Fatal(got, err, c.sets)
	}
	c = &fakeConsole{mode: 0x01F7, fails: map[int]error{1: errors.New("アクセスが拒否されました。")}}
	r := strings.NewReader("pw\r\n")
	_, err = ReadPasswordLine(r, c)
	if err == nil || !strings.HasPrefix(err.Error(), "アクセスが拒否されました。") || len(c.sets) != 1 || r.Len() != 4 {
		t.Fatal(err, c.sets)
	}
	c = &fakeConsole{mode: 0x01F7, fails: map[int]error{2: errors.New("x")}}
	if got, err := ReadPasswordLine(strings.NewReader("pw\r\n"), c); got != "pw" || err != nil {
		t.Fatal(got, err)
	}
}
