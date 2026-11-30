// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// apiSite is the part of a site the CLI prints.
type apiSite struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Pool    string   `json:"pool"`
	State   string   `json:"state"`
	Domains []string `json:"domains"`
}

// siteCmd runs "site create/delete/list" through the panel's API
// (ADR-0058): a site gets its account, its domains and its virtual host
// like in the panel, as a static site; the panel changes it afterwards.
//
//	site create NAME DOMAIN[,DOMAIN...] [POOL]
//	site delete NAME
//	site list
//	site move [-allow-no-quota] [-wait] NAME POOL
func siteCmd(ctx context.Context, args []string, out io.Writer) error {
	switch {
	case len(args) >= 1 && args[0] == "move":
		return siteMoveCmd(ctx, args[1:], out)
	case len(args) == 1 && args[0] == "list":
		var r struct {
			Sites []apiSite `json:"sites"`
		}

		if err := apiDo(ctx, http.MethodGet, "/sites", nil, &r); err != nil {
			return err
		}

		for _, s := range r.Sites {
			fmt.Fprintf(out, "%s\ttype=%s\tpool=%s\tstate=%s\tdomains=%s\n", s.Name, s.Type, s.Pool, s.State, strings.Join(s.Domains, ","))
		}
	case (len(args) == 3 || len(args) == 4) && args[0] == "create":
		in := struct {
			Name    string   `json:"name"`
			Domains []string `json:"domains"`
			Pool    string   `json:"pool,omitempty"`
		}{Name: args[1], Domains: strings.Split(args[2], ",")}

		if len(args) == 4 {
			in.Pool = args[3]
		}

		var s apiSite
		if err := apiDo(ctx, http.MethodPost, "/sites", in, &s); err != nil {
			return err
		}

		fmt.Fprintf(out, "created site %s (pool %s, domains %s)\n", s.Name, s.Pool, strings.Join(s.Domains, ","))
	case len(args) == 2 && args[0] == "delete":
		if err := apiDo(ctx, http.MethodDelete, "/sites/"+url.PathEscape(args[1]), nil, nil); err != nil {
			return err
		}

		fmt.Fprintf(out, "deleted site %s\n", args[1])
	default:
		return errUsage
	}

	return nil
}

// apiMove is the part of a move the CLI prints.
type apiMove struct {
	FromPool string `json:"fromPool"`
	ToPool   string `json:"toPool"`
	Phase    string `json:"phase"`
	Running  bool   `json:"running"`
	Error    string `json:"error"`
	OldCopy  string `json:"oldCopy"`
}

// moveWaitEvery is how often "site move -wait" asks for the state.
var moveWaitEvery = 2 * time.Second

// siteMoveCmd starts moving a site to another storage pool (ADR-0082);
// with -wait it follows the move until it ends and fails when the move
// did not finish.
func siteMoveCmd(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("site move", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	noQuota := fs.Bool("allow-no-quota", false, "")
	wait := fs.Bool("wait", false, "")

	if fs.Parse(args) != nil || fs.NArg() != 2 {
		return errUsage
	}

	name, path := fs.Arg(0), "/sites/"+url.PathEscape(fs.Arg(0))+"/move"
	in := struct {
		Pool         string `json:"pool"`
		AllowNoQuota bool   `json:"allowNoQuota,omitempty"`
	}{Pool: fs.Arg(1), AllowNoQuota: *noQuota}

	var m apiMove
	if err := apiDo(ctx, http.MethodPost, path, in, &m); err != nil {
		return err
	}

	fmt.Fprintf(out, "moving site %s from pool %s to %s\n", name, m.FromPool, m.ToPool)

	if !*wait {
		return nil
	}

	phase := m.Phase
	fmt.Fprintln(out, phase)

	for m.Running {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(moveWaitEvery):
		}

		if err := apiDo(ctx, http.MethodGet, path, nil, &m); err != nil {
			return err
		}

		if m.Phase != phase {
			phase = m.Phase
			fmt.Fprintln(out, phase)
		}
	}

	if m.Phase != "done" {
		return fmt.Errorf("the move of %s ended %s: %s", name, m.Phase, m.Error)
	}

	if m.Error != "" {
		fmt.Fprintf(out, "note: %s\n", m.Error)
	}

	return nil
}
