package jobs

import (
	"sync"

	"github.com/google/uuid"
)

// Registro guarda os ids das rotinas de fundo que ESTE processo está rodando (DUP-223): a execução da migração do GestãoClick e o
// lote de notas usavam, cada um, um sync.Map com LoadOrStore ao iniciar, Delete no defer e Load para o cancelar saber se deve esperar
// ou cancelar na hora. O valor zero está pronto para uso; não copie depois de usar. Não há «Aguardar»: um teste de banco que precise
// esperar o fim usa dbtest.Esperar com Rodando.
type Registro struct {
	mu  sync.Mutex
	ids map[uuid.UUID]struct{}
}

// Iniciar marca o id como rodando. Se o id já roda neste processo, ok é falso e quem chamou não inicia nada. Quando ok, fim libera o
// id (use `defer fim()`); chamar fim mais de uma vez é seguro e só a primeira chamada libera.
func (r *Registro) Iniciar(id uuid.UUID) (fim func(), ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ja := r.ids[id]; ja {
		return func() {}, false
	}
	if r.ids == nil {
		r.ids = map[uuid.UUID]struct{}{}
	}
	r.ids[id] = struct{}{}
	var uma sync.Once
	return func() {
		uma.Do(func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			delete(r.ids, id)
		})
	}, true
}

// Rodando diz se este processo está rodando o id.
func (r *Registro) Rodando(id uuid.UUID) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.ids[id]
	return ok
}

// IDs devolve os ids que este processo está rodando (fatia nunca nula, em ordem qualquer), para o `NOT (id = ANY($n))` que recupera
// o que nenhum processo roda mais.
func (r *Registro) IDs() []uuid.UUID {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]uuid.UUID, 0, len(r.ids))
	for id := range r.ids {
		out = append(out, id)
	}
	return out
}
