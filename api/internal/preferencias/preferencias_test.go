package preferencias

import (
	"errors"
	"strings"
	"testing"

	"nitrous/api/internal/platform/apperr"
)

func TestChaveValida(t *testing.T) {
	for k := range chaves {
		if err := chaveValida(k); err != nil {
			t.Errorf("chaveValida(%q)=%v", k, err)
		}
	}
	for _, k := range []string{"dock", "visao_pedidos", "visao_entregas", "tamanho_tela", "aviso_notificacao", "implantacao"} {
		if _, ok := chaves[k]; !ok {
			t.Errorf("chave conhecida %q sumiu da lista", k)
		}
	}
	for _, k := range []string{"", "inventada", "Dock", "dock ", "../dock", "dock'; drop"} {
		err := chaveValida(k)
		var e *apperr.Error
		if !errors.As(err, &e) || e.Kind != apperr.KindNotFound {
			t.Errorf("chaveValida(%q)=%v, esperava não encontrado", k, err)
		}
	}
}

func TestDecodificar(t *testing.T) {
	type alvo struct {
		A int    `json:"a"`
		B string `json:"b"`
	}
	ok := []string{`{"a":1,"b":"x"}`, `{}`, `{"a":2}`, "{\"a\":3}\n", ` {"a":4} `}
	for _, raw := range ok {
		var v alvo
		if err := decodificar([]byte(raw), &v); err != nil {
			t.Errorf("decodificar(%s)=%v", raw, err)
		}
	}
	ruins := []string{``, `{`, `não é json`, `[]`, `{"a":"texto"}`, `{"a":1,"extra":true}`, `{"a":1.5}`}
	for _, raw := range ruins {
		var v alvo
		err := decodificar([]byte(raw), &v)
		var e *apperr.Error
		if !errors.As(err, &e) || e.Kind != apperr.KindInvalid {
			t.Errorf("decodificar(%q)=%v, esperava inválido", raw, err)
		}
	}
	// SEG-23: sobra depois do valor é recusada com mensagem própria.
	sobras := []string{`{"a":1} lixo`, `{"a":1}{"a":2}`, `{"a":1}{}`, `{"a":1}[]`, `{"a":1} 2`, `{"a":1}"x"`}
	for _, raw := range sobras {
		var v alvo
		err := decodificar([]byte(raw), &v)
		var e *apperr.Error
		if !errors.As(err, &e) || e.Kind != apperr.KindInvalid || !strings.Contains(e.Msg, "depois do JSON") {
			t.Errorf("decodificar(%q)=%v, esperava inválido por sobra", raw, err)
		}
	}
}
