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
	"sync"

	"github.com/hdm/jarm-go"

	"github.com/kechol/buhin/internal/config"
)

// jarmReadMax is how much of each answer the reference implementation reads.
const jarmReadMax = 1484

// JARM fingerprints the TLS server at hostPort with the ten ClientHellos
// of the reference algorithm (spec §4.1). Each goes on its own connection,
// made like an HTTPS request's (destination check, the user's proxy) and
// within the per-host limits, which also bound how many run at once.
func JARM(ctx context.Context, f *Fetcher, hostPort string) (string, error) {
	host, ps, err := net.SplitHostPort(hostPort)
	if err != nil {
		return "", err
	}
	port, _ := strconv.Atoi(ps)
	probes := jarm.GetProbes(host, port)
	raw := make([]string, len(probes))
	errs := make([]error, len(probes))
	var wg sync.WaitGroup
	for i, p := range probes {
		wg.Go(func() { raw[i], errs[i] = f.jarmProbe(ctx, host, hostPort, p) })
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return "", err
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
	const none = "|||"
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
		return none, nil
	}
	defer conn.Close()
	deadline, _ := pctx.Deadline()
	conn.SetDeadline(deadline)
	if _, err := conn.Write(jarm.BuildProbe(p)); err != nil {
		return none, nil
	}
	if r, err := jarm.ParseServerHello(readRecord(conn), p); err == nil {
		return r, nil
	}
	return none, nil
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
