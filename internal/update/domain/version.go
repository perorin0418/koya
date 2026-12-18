package domain

import (
	"strconv"
	"strings"
)

// Version は koya の版（値オブジェクト。読み方は INV-0403・REQ-0012-09）。
// 元の文字列のまま持ち、比べるときだけ読む（お知らせ・本体の更新の文には元の文字列のまま出す）。
type Version string

// DevVersion は、埋め込んだ値もビルド情報の版も無いときの版（INV-0402）。
const DevVersion Version = "dev"

// CurrentVersion は今の koya の版を決める（INV-0402）。
// embedded はビルドのときに -X main.version で埋め込んだ値、buildMain は Go のビルド情報の本体の版（無ければ空）。
func CurrentVersion(embedded, buildMain string) Version {
	if embedded != "" {
		return Version(embedded)
	}
	if buildMain != "" && buildMain != "(devel)" {
		return Version(buildMain)
	}
	return DevVersion
}

// parse は版を 3 つの整数に読む（INV-0403）。
// 先頭の v を 1 つだけ除き、最初の - か + から右を捨て、. で分けてちょうど 3 つの整数のときだけ読める。
func (v Version) parse() ([3]int, bool) {
	var out [3]int
	s := strings.TrimPrefix(string(v), "v")
	// v0.4.0-dev+abc のような後ろの部分は比べない
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// Readable は、版が INV-0403 の読み方で読めるかを返す。
func (v Version) Readable() bool {
	_, ok := v.parse()
	return ok
}

// Compare は 2 つの版を比べる（a が古ければ -1、同じなら 0、新しければ 1）。
// どちらかが読めなければ ok=false（比べられない。INV-0403・REQ-0012-09）。
func Compare(a, b Version) (cmp int, ok bool) {
	pa, ok1 := a.parse()
	pb, ok2 := b.parse()
	if !ok1 || !ok2 {
		return 0, false
	}
	for i := 0; i < 3; i++ {
		switch {
		case pa[i] < pb[i]:
			return -1, true
		case pa[i] > pb[i]:
			return 1, true
		}
	}
	return 0, true
}

// OlderThan は、v が読めて latest も読め、v の方が古いかを返す（お知らせ・本体の更新の「新しい版がある」）。
func (v Version) OlderThan(latest Version) bool {
	c, ok := Compare(v, latest)
	return ok && c < 0
}
