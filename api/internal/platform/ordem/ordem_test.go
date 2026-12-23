package ordem

import (
	"slices"
	"testing"

	"github.com/google/uuid"
)

func TestUUIDsOrdemFixa(t *testing.T) {
	ids := []uuid.UUID{
		uuid.MustParse("00000000-0000-0000-0000-000000000001"),
		uuid.MustParse("00000000-0000-0000-0000-0000000000ff"),
		uuid.MustParse("10000000-0000-0000-0000-000000000000"),
		uuid.MustParse("a0000000-0000-0000-0000-000000000000"),
		uuid.MustParse("ff000000-0000-0000-0000-000000000000"),
	}
	m := map[uuid.UUID]bool{}
	for _, i := range []int{3, 0, 4, 2, 1} {
		m[ids[i]] = true
	}
	for range 100 {
		if got := UUIDs(m); !slices.Equal(got, ids) {
			t.Fatalf("ordem = %v, quer %v", got, ids)
		}
	}
	if got := UUIDs(map[uuid.UUID]int{}); len(got) != 0 {
		t.Fatalf("mapa vazio deu %v", got)
	}
}
