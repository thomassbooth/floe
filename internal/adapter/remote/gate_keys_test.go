package remote

import (
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/gate"
)

// However many keys a command has, all arrive in their order, in as few requests as can be.
func TestPropertyKeysAreSplitIntoRequestsThatFit(t *testing.T) {
	t.Parallel()
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 9))
		keys := make([]domain.Key, 1+r.IntN(3*gate.MaxKeys))
		named := r.IntN(60)
		for i := range keys {
			keys[i] = domain.Key{Code: '界', Text: "界"}
			if r.IntN(len(keys)) < named {
				keys[i] = []domain.Key{{Code: domain.KeyEnter}, {Code: 'c', Mod: domain.ModCtrl}, {Code: domain.KeyTab}}[r.IntN(3)]
			}
		}
		var back []domain.Key
		all := inRequests(keys)
		for i, some := range all {
			back = append(back, some...)
			if _, err := gate.EncodeRequest(1, gate.SendKeys{Window: 1, Keys: toGateKeys(some)}); err != nil {
				t.Fatalf("seed %d: %v", seed, err)
			}
			if i > 0 {
				more := append(append([]domain.Key{}, all[i-1]...), some[0])
				if _, err := gate.EncodeRequest(1, gate.SendKeys{Window: 1, Keys: toGateKeys(more)}); err == nil {
					t.Fatalf("seed %d: one of %d keys had room for more", seed, len(all[i-1]))
				}
			}
		}
		if !reflect.DeepEqual(back, keys) {
			t.Fatalf("seed %d: %d keys became %d", seed, len(keys), len(back))
		}
	}
}
