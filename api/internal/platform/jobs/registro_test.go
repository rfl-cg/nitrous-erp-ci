package jobs

import (
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
)

func TestRegistroSegundoIniciarRecusaELiberaComFim(t *testing.T) {
	var r Registro
	id := uuid.New()
	if r.Rodando(id) {
		t.Fatal("id novo não deveria estar rodando")
	}
	fim, ok := r.Iniciar(id)
	if !ok || !r.Rodando(id) {
		t.Fatalf("o 1º Iniciar deveria entrar (ok=%v, rodando=%v)", ok, r.Rodando(id))
	}
	if fim2, ok2 := r.Iniciar(id); ok2 {
		t.Fatal("o 2º Iniciar do mesmo id deveria recusar")
	} else {
		fim2() // o fim de quem foi recusado não pode liberar o id de quem roda
		if !r.Rodando(id) {
			t.Fatal("o fim de um Iniciar recusado liberou o id de quem roda")
		}
	}
	fim()
	if r.Rodando(id) {
		t.Fatal("fim deveria liberar o id")
	}
	if _, ok := r.Iniciar(id); !ok {
		t.Fatal("depois do fim, o id deveria poder iniciar de novo")
	}
}

func TestRegistroFimDuasVezesNaoLiberaQuemIniciouDepois(t *testing.T) {
	var r Registro
	id := uuid.New()
	fim, _ := r.Iniciar(id)
	fim()
	fim()
	if _, ok := r.Iniciar(id); !ok {
		t.Fatal("o id deveria estar livre")
	}
	fim() // fim antigo, chamado de novo: não pode soltar o id do novo Iniciar
	if !r.Rodando(id) {
		t.Fatal("um fim velho liberou o id de um Iniciar posterior")
	}
}

func TestRegistroIdsDiferentesConvivemEIDsLista(t *testing.T) {
	var r Registro
	if got := r.IDs(); got == nil || len(got) != 0 {
		t.Fatalf("IDs de um registro vazio deveria ser fatia vazia não nula, veio %#v", got)
	}
	a, b := uuid.New(), uuid.New()
	fimA, okA := r.Iniciar(a)
	_, okB := r.Iniciar(b)
	if !okA || !okB {
		t.Fatalf("ids diferentes deveriam conviver (a=%v, b=%v)", okA, okB)
	}
	if len(r.IDs()) != 2 {
		t.Fatalf("IDs deveria listar 2, veio %d", len(r.IDs()))
	}
	fimA()
	if got := r.IDs(); len(got) != 1 || got[0] != b {
		t.Fatalf("IDs depois de liberar a: %v", got)
	}
}

func TestRegistroCemGoroutinesNoMesmoIDSoUmaEntra(t *testing.T) {
	var r Registro
	id := uuid.New()
	var entraram atomic.Int32
	var wg sync.WaitGroup
	largada := make(chan struct{})
	for range 100 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-largada
			if _, ok := r.Iniciar(id); ok {
				entraram.Add(1)
			}
		}()
	}
	close(largada)
	wg.Wait()
	if n := entraram.Load(); n != 1 {
		t.Fatalf("só uma goroutine deveria entrar, entraram %d", n)
	}
}
