package db

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
)

func TestConferirIdsSemIdsNaoConsulta(t *testing.T) {
	f := apperr.Fields{}
	// tx nula: lista vazia não chega ao banco, como nas cópias de antes (que voltavam antes da consulta)
	if err := ConferirIds(context.Background(), nil, f, "loja_id", Lojas, MsgRegistroInexistente); err != nil || len(f) != 0 {
		t.Fatalf("err %v, campos %v", err, f)
	}
	if err := ConferirIds(context.Background(), nil, f, "x", "nao_existe", MsgRegistroInexistente); err != nil {
		t.Fatalf("lista vazia com tipo desconhecido passava antes e continua passando: %v", err)
	}
}

func TestConferirIdsEntidadeDesconhecidaEhErro(t *testing.T) {
	// antes: map[...]tipo devolvia "" e o banco respondia erro de SQL; agora o erro diz qual entidade, sem ir ao banco
	err := ConferirIds(context.Background(), nil, apperr.Fields{}, "x", "nao_existe", MsgRegistroInexistente, uuid.New())
	if err == nil || !strings.Contains(err.Error(), `"nao_existe" não registrada`) {
		t.Fatalf("err = %v", err)
	}
}

func TestRegistrarEntidadeRecusa(t *testing.T) {
	casos := []struct {
		nome         Entidade
		tabela, quer string
	}{
		{"teste.duplicada", "lojas", ""},
		{Lojas, "lojas", "já registrada"},
		{"teste.tabela_ruim", "lojas; DROP TABLE x", "inválida"},
		{"teste.maiuscula", "Lojas", "inválida"},
		{"", "lojas", "nome vazio"},
	}
	for _, c := range casos {
		t.Run(string(c.nome)+"/"+c.tabela, func(t *testing.T) {
			defer func() {
				r := recover()
				if c.quer == "" {
					if r != nil {
						t.Fatalf("pânico inesperado: %v", r)
					}
					return
				}
				if r == nil || !strings.Contains(r.(string), c.quer) {
					t.Fatalf("pânico = %v, quer %q", r, c.quer)
				}
			}()
			RegistrarEntidade(c.nome, c.tabela, "")
		})
	}
	if _, ok := consultaDe("teste.tabela_ruim"); ok {
		t.Fatal("tabela inválida ficou no catálogo")
	}
	catalogoMu.Lock()
	delete(catalogo, "teste.duplicada")
	catalogoMu.Unlock()
}

func TestMensagemPadraoIgualAntes(t *testing.T) {
	if MsgRegistroInexistente != "Algum registro selecionado não existe ou foi excluído." {
		t.Fatal("a mensagem dos módulos mudou")
	}
}

func TestTiposConferirDizOTipoDesconhecido(t *testing.T) {
	tipos := Tipos{"lojas": Lojas}
	// DUP-67b: antes o erro dizia `entidade "" não registrada` (o zero do mapa); agora diz o tipo que a casca recebeu
	err := tipos.Conferir(context.Background(), nil, apperr.Fields{}, "x", "lojs", MsgRegistroInexistente, uuid.New())
	if err == nil || !strings.Contains(err.Error(), `entidade não registrada para o tipo "lojs"`) {
		t.Fatalf("err = %v", err)
	}
	// lista vazia passa sem olhar o tipo nem ir ao banco (tx nula), como nas cópias de antes
	for _, tipo := range []string{"lojs", "lojas"} {
		f := apperr.Fields{}
		if err := tipos.Conferir(context.Background(), nil, f, "x", tipo, MsgRegistroInexistente); err != nil || len(f) != 0 {
			t.Fatalf("%s: err %v, campos %v", tipo, err, f)
		}
	}
}

// ITM-24: com trava, a conferência conta as linhas travadas (agregado não aceita FOR SHARE), sempre em ordem de id.
func TestConsultaTravandoContaAsLinhasTravadasEmOrdem(t *testing.T) {
	q, ok := consultaTravando(Itens, TravaCompartilhada)
	quer := `SELECT count(*) FROM (SELECT id FROM itens WHERE id = ANY($1) AND deleted_at IS NULL AND NOT possui_variacoes ORDER BY id FOR SHARE) travados`
	if !ok || q != quer {
		t.Fatalf("consulta:\n  veio %s\n  quer %s", q, quer)
	}
	sem, _ := consultaTravando(Itens, "")
	if de, _ := consultaDe(Itens); sem != de || !strings.HasPrefix(de, "SELECT count(DISTINCT id) FROM itens WHERE id = ANY($1)") {
		t.Fatalf("sem trava a consulta muda: %s / %s", sem, de)
	}
	if err := ConferirIdsTravando(context.Background(), nil, apperr.Fields{}, "x", Itens, MsgRegistroInexistente, TravaCompartilhada); err != nil {
		t.Fatalf("lista vazia não vai ao banco: %v", err)
	}
	if err := (Tipos{}).ConferirTravando(context.Background(), nil, apperr.Fields{}, "x", "nao_existe", MsgRegistroInexistente, TravaCompartilhada, uuid.New()); err == nil || !strings.Contains(err.Error(), `"nao_existe"`) {
		t.Fatalf("tipo desconhecido: %v", err)
	}
}
