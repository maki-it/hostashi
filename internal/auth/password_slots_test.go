// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/argon2"
)

// Parallel logins never run more Argon2id hashes at once than there are
// slots, so their memory stays bounded; every one still gets its answer.
func TestHashSlotsBoundParallelHashes(t *testing.T) {
	h, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}

	var running, most atomic.Int32

	argonIDKey = func(password, salt []byte, tm, m uint32, p uint8, n uint32) []byte {
		cur := running.Add(1)
		defer running.Add(-1)

		for {
			old := most.Load()
			if cur <= old || most.CompareAndSwap(old, cur) {
				break
			}
		}

		time.Sleep(5 * time.Millisecond)

		return argon2.IDKey(password, salt, tm, m, p, n)
	}

	t.Cleanup(func() { argonIDKey = argon2.IDKey })

	const logins = 4 * 8

	var wg sync.WaitGroup

	ok := make(chan bool, logins)

	for i := range logins {
		wg.Go(func() {
			pw := "correct horse battery staple"
			if i%2 == 1 {
				pw = "wrong horse battery staple"
			}

			got, err := VerifyPassword(h, pw)
			ok <- err == nil && got == (i%2 == 0)
		})
	}

	wg.Wait()
	close(ok)

	for good := range ok {
		if !good {
			t.Fatal("a parallel verification gave the wrong answer")
		}
	}

	if n := most.Load(); n < 1 || int(n) > cap(hashSlots) {
		t.Fatalf("%d hashes ran at once, want 1 to %d", n, cap(hashSlots))
	}

	if cap(hashSlots) > 4 {
		t.Fatalf("%d slots, want at most 4", cap(hashSlots))
	}
}
