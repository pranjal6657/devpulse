package ai

import (
	"fmt"
	"strings"
	"time"
)

type rule struct {
	words []string
	cause string
	steps []string
}

var table = []rule{
	{[]string{"connection refused", "refused"}, "Nothing is listening on that port. The service crashed, is restarting, or the port in the URL is wrong.",
		[]string{"Check the process or container is running (docker compose ps, systemctl status).", "Read the service's own logs for a crash or startup error.", "Confirm the URL's port matches the port the service listens on."}},
	{[]string{"no such host", "lookup ", "dns"}, "The hostname does not resolve. The DNS record may be missing, expired or misspelled.",
		[]string{"Run nslookup on the hostname from the DevPulse server.", "Check the DNS record and its expiry at your domain provider."}},
	{[]string{"timeout", "deadline exceeded", "timed out"}, "The service did not answer in time. It may be overloaded, stuck, or blocked by a firewall.",
		[]string{"Check CPU, memory and database connections on the service.", "Check firewall and security-group rules between DevPulse and the service.", "Try the URL with curl -m 10 -i to see where it hangs."}},
	{[]string{"x509", "certificate", "tls:"}, "A TLS certificate problem: it may be expired, self-signed or issued for another hostname.",
		[]string{"Check the certificate's expiry date and hostname.", "Renew it, for example with certbot renew."}},
	{[]string{"blocked address"}, "DevPulse's safety rules blocked this address (for example a private network or cloud-metadata address).",
		[]string{"Use a public URL, or set ALLOW_PRIVATE_TARGETS=true for internal services you trust."}},
	{[]string{"reset by peer", "unexpected eof"}, "The connection was cut by the other side, often a crash mid-request or a proxy dropping it.",
		[]string{"Check the service and any reverse proxy in front of it for crashes or restarts."}},
	{[]string{"http 502", "http 504"}, "A gateway or proxy is running but the application behind it is down or too slow.",
		[]string{"Check the upstream application the proxy forwards to.", "Check the proxy's error log for upstream errors."}},
	{[]string{"http 503"}, "The service is up but refusing work: overloaded, in maintenance, or still starting.",
		[]string{"Check load and recent deployments.", "Look for a maintenance mode or a failing dependency such as the database."}},
	{[]string{"http 500"}, "The application hit an unhandled error while serving the request.",
		[]string{"Read the application error log around the incident start.", "Check what was deployed or changed just before the failure."}},
	{[]string{"http 401", "http 403"}, "The endpoint rejected the request, so it may now need authentication or its rules changed.",
		[]string{"Point DevPulse at a public health endpoint that needs no login."}},
	{[]string{"http 404"}, "The URL path no longer exists. A route may have been renamed or removed.",
		[]string{"Open the URL in a browser and confirm the health path is correct."}},
}

func rules(in Input) Analysis {
	text := strings.ToLower(strings.Join(append(append([]string{}, in.Errors...), in.Logs...), "\n"))
	a := Analysis{Provider: "rules", Causes: []string{}, Steps: []string{}}
	for _, r := range table {
		for _, w := range r.words {
			if strings.Contains(text, w) {
				a.Causes = append(a.Causes, r.cause)
				a.Steps = append(a.Steps, r.steps...)
				break
			}
		}
	}
	if len(a.Causes) == 0 {
		a.Causes = []string{"The cause is not clear from the recorded errors."}
		a.Steps = []string{"Read the service's own logs around the time the incident started.", "Check recent deployments or configuration changes.", "Test the URL by hand with curl -i."}
	}
	if len(a.Causes) > 4 {
		a.Causes = a.Causes[:4]
	}
	if len(a.Steps) > 6 {
		a.Steps = a.Steps[:6]
	}
	end := time.Now()
	if in.Ended != nil {
		end = *in.Ended
	}
	d := span(end.Sub(in.Started))
	if in.Open {
		a.Summary = fmt.Sprintf("%s is down and has been failing for %s.", in.App, d)
	} else {
		a.Summary = fmt.Sprintf("%s was down for %s and has recovered.", in.App, d)
		a.Steps = append(a.Steps, "Review what changed shortly before the incident so it does not repeat.")
	}
	if e := clean(in.Errors, 1, 160); len(e) > 0 {
		a.Summary += " Latest failure: " + e[0] + "."
	}
	return a
}

func span(d time.Duration) string {
	s := int(d.Seconds())
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm %ds", s/60, s%60)
	}
	return fmt.Sprintf("%dh %dm", s/3600, s%3600/60)
}
