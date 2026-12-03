package learning

import (
	"net"
	"testing"

	"github.com/stretchr/testify/require"
)

// fakeClamd answers one INSTREAM scan with reply.
func fakeClamd(t *testing.T, reply string) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		buf := make([]byte, 64<<10)
		for {
			n, err := c.Read(buf)
			if err != nil || (n >= 4 && string(buf[n-4:n]) == "\x00\x00\x00\x00") {
				break
			}
		}
		_, _ = c.Write([]byte(reply))
	}()
	return ln.Addr().String()
}

func TestClamScannerFailsClosed(t *testing.T) {
	require.NoError(t, clamScanner{addr: fakeClamd(t, "stream: OK\x00")}.Scan("a.pdf", []byte("%PDF-1.4 clean")))
	require.ErrorIs(t, clamScanner{addr: fakeClamd(t, "stream: Eicar-Signature FOUND\x00")}.Scan("a.pdf", []byte("x")), ErrUploadUnsafe)
	require.ErrorIs(t, clamScanner{addr: fakeClamd(t, "garbage")}.Scan("a.pdf", []byte("x")), ErrUploadUnsafe)
	require.ErrorIs(t, clamScanner{addr: "127.0.0.1:1"}.Scan("a.pdf", []byte("x")), ErrUploadUnsafe, "scanner down means reject")
	m := multiScanner{builtinScanner{}, clamScanner{addr: "127.0.0.1:1"}}
	require.ErrorIs(t, m.Scan("a.pdf", []byte("%PDF-1.4")), ErrUploadUnsafe)
	require.Equal(t, "clamd", clamScanner{}.Name())
	require.Equal(t, "abc", truncate("abcdef", 3)[:3])
	require.Equal(t, "document", contentTypeFor("text"))
	require.Equal(t, "", firstOr(nil, 3))
	require.Nil(t, scopeArg(nil))
	require.Nil(t, nullIfEmpty("  "))
	require.Equal(t, []string{}, nonNilStr(nil))
	require.Equal(t, "a,b", joinStr([]string{"a", "b"}))
	require.Equal(t, 5, maxInt(5, 2))
}
