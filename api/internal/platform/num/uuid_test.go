package num

import (
	"testing"

	"github.com/google/uuid"
)

func TestUUIDOuNil(t *testing.T) {
	if UUIDOuNil(uuid.Nil) != nil {
		t.Fatal("UUID zerado deve virar nil")
	}
	id := uuid.New()
	p := UUIDOuNil(id)
	if p == nil || *p != id {
		t.Fatalf("UUIDOuNil(%s)=%v", id, p)
	}
}
