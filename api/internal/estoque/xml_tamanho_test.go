package estoque

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// DUP-94: o XML de compra acima do teto dá a mensagem do tamanho (no service, para a API e o MCP), não «XML inválido».
// Antes a API lia só 5 MB, cortava o arquivo em silêncio e o leitor reclamava do conteúdo.
func TestLerXMLAcimaDoTeto(t *testing.T) {
	ctx := authctx.With(context.Background(), authctx.Principal{Perms: []string{"estoque.compras.importar"}})
	var s Service // a conferência vem antes de qualquer acesso ao banco
	_, err := s.LerXML(ctx, bytes.Repeat([]byte(" "), MaxXMLCompra+1))
	var e *apperr.Error
	if !errors.As(err, &e) || e.Kind != apperr.KindInvalid || e.Msg != "O XML passa de 5 MB." {
		t.Fatalf("XML acima do teto: %v", err)
	}
	// No teto exato não é o tamanho que recusa (o conteúdo em branco é que é inválido).
	_, err = s.LerXML(ctx, bytes.Repeat([]byte(" "), MaxXMLCompra))
	if err == nil || (errors.As(err, &e) && e.Msg == "O XML passa de 5 MB.") {
		t.Fatalf("XML no teto não deveria cair no tamanho: %v", err)
	}
}
