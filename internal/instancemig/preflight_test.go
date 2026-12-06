// SPDX-License-Identifier: AGPL-3.0-or-later

package instancemig

import (
	"reflect"
	"testing"
)

func TestPreflight(t *testing.T) {
	m := Manifest{Version: "1.24.0", Schema: 86, Pools: []string{"default", "vol1"}, PHP: []string{"8.3", "8.4"}}
	ok := Target{Version: "1.24.0", Schema: 86, Pools: []string{"default", "vol1", "vol2"}, PHP: []string{"8.3", "8.4", "8.5"}}

	for name, tc := range map[string]struct {
		target Target
		want   []Problem
	}{
		"ready": {target: ok},
		"older target": {
			target: Target{Version: "1.23.0", Schema: 85, Pools: ok.Pools, PHP: ok.PHP},
			want:   []Problem{{Code: ProblemVersion, Detail: "1.24.0"}, {Code: ProblemSchema}},
		},
		"used target": {
			target: Target{Version: "1.24.0", Schema: 86, Sites: 1, Pools: ok.Pools, PHP: ok.PHP},
			want:   []Problem{{Code: ProblemNotEmpty}},
		},
		"missing pool and php": {
			target: Target{Version: "1.24.0", Schema: 86, Pools: []string{"default"}, PHP: []string{"8.4"}},
			want:   []Problem{{Code: ProblemPool, Detail: "vol1"}, {Code: ProblemPHP, Detail: "8.3"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := Preflight(m, tc.target); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}
