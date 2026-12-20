// SPDX-License-Identifier: GPL-3.0-only

package collect

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"

	"github.com/hdm/jarm-go"

	"github.com/kechol/buhin/internal/config"
)

// jarmReadMax is how much of each answer the reference implementation reads.
const jarmReadMax = 1484

// JARM fingerprints the TLS server at host:port with the ten ClientHellos
// of the reference algorithm (spec §4.1). Each goes on its own connection,
// made like an HTTPS request's (destination check, the user's proxy) and
// within the per-host limits.
func JARM(ctx context.Context, f *Fetcher, host string, port int) (string, error) {
	hostPort := net.JoinHostPort(host, strconv.Itoa(port))
	var raw []string
	for _, p := range jarm.GetProbes(host, port) {
		r, err := f.jarmProbe(ctx, host, hostPort, p)
		if err != nil {
			return "", err
		}
		raw = append(raw, r)
	}
	h := jarm.RawHashToFuzzyHash(strings.Join(raw, ","))
	if strings.Trim(h, "0") == "" {
		return "", errors.New("no TLS handshake was answered")
	}
	return h, nil
}

// jarmProbe sends one ClientHello and returns its raw fingerprint; a
// connection that fails or gets no ServerHello counts as "|||", as in the
// reference, but a refused destination or an expired context is an error.
func (f *Fetcher) jarmProbe(ctx context.Context, host, hostPort string, p jarm.JarmProbeOptions) (string, error) {
	release, err := f.wait(ctx, host)
	if err != nil {
		return "", err
	}
	defer release()
	pctx, cancel := context.WithTimeout(ctx, config.JARMProbeTimeout)
	defer cancel()
	conn, err := f.connect(pctx, hostPort)
	if err != nil {
		if errors.Is(err, ErrRefused) || ctx.Err() != nil {
			return "", err
		}
		return "|||", nil
	}
	defer conn.Close()
	deadline, _ := pctx.Deadline()
	conn.SetDeadline(deadline)
	if _, err := conn.Write(jarm.BuildProbe(p)); err != nil {
		return "|||", nil
	}
	data := readRecord(conn)
	r, err := jarm.ParseServerHello(data, p)
	if err != nil {
		return "|||", nil
	}
	return r, nil
}

// readRecord reads the first TLS record of an answer, up to jarmReadMax
// bytes: what a single read gets in the reference, without depending on
// how the network splits it.
func readRecord(r io.Reader) []byte {
	buf := make([]byte, 5, jarmReadMax)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil
	}
	n := min(5+int(binary.BigEndian.Uint16(buf[3:5])), jarmReadMax)
	buf = buf[:n]
	got, _ := io.ReadFull(r, buf[5:])
	return buf[:5+got]
}
