package app_test

// ROB-63: a liberação da reserva de envio, depois de uma chamada à SEFAZ, não engole mais o erro do banco. Com o banco recusando o
// UPDATE que solta a reserva, o usuário recebe o conflito de sempre MAIS o aviso de que a reserva se libera sozinha; com o banco bem,
// a frase de hoje não muda. Nenhuma emissão nem regra fiscal muda: só o caminho de erro.

import (
	"context"
	"strings"
	"testing"
)

const (
	avisoReservaTeste = "A reserva de envio desta nota não pôde ser liberada agora; será liberada automaticamente em alguns minutos."
	// O gatilho simula o banco recusando só a liberação (transmitindo_desde deixa de ser nulo e volta a ser).
	funcRecusaLiberacao = `CREATE OR REPLACE FUNCTION rob63_recusa_liberacao() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'rob63: banco recusou a liberação da reserva'; END $$`
	gatilhoRecusaLiberacao = `CREATE TRIGGER rob63_recusa_liberacao BEFORE UPDATE ON notas_fiscais
		FOR EACH ROW WHEN (OLD.transmitindo_desde IS NOT NULL AND NEW.transmitindo_desde IS NULL) EXECUTE FUNCTION rob63_recusa_liberacao()`
)

func TestFiscalReservaNaoLiberadaAvisaOUsuario(t *testing.T) {
	casos := []struct {
		nome    string
		prepara func(f *sefazFalsa)
		frase   string // a frase de hoje, que não pode mudar
	}{
		{"falhaEnvio", func(f *sefazFalsa) { f.cai.Store(true) }, "consulta a SEFAZ antes de reenviar"},
		{"aguardandoConfirmacao", func(f *sefazFalsa) { f.cstat.Store(105) }, "O Nitrous não reenvia sem consultar antes"},
	}
	for _, cs := range casos {
		t.Run(cs.nome, func(t *testing.T) {
			f := &sefazFalsa{}
			h, c, x := cenarioEmissao(t, "Reserva "+cs.nome, comFalsa(f), false)
			ctx := context.Background()
			cs.prepara(f)

			// banco bem: a frase de hoje, sem aviso.
			bem := novaNFe(t, c, x, nil)["id"].(string)
			r := c.do("POST", "/v1/fiscal/nfe/"+bem+"/emitir", nil)
			expect(t, r, 409)
			if !strings.Contains(string(r.Body), cs.frase) || strings.Contains(string(r.Body), avisoReservaTeste) {
				t.Fatalf("com o banco bem: %s", r.Body)
			}

			// banco recusando a liberação: a frase de hoje mais o aviso, e a nota segue «transmitindo».
			for _, ddl := range []string{funcRecusaLiberacao, gatilhoRecusaLiberacao} {
				if _, err := h.db.Sys.Exec(ctx, ddl); err != nil {
					t.Fatal(err)
				}
			}
			t.Cleanup(func() {
				_, _ = h.db.Sys.Exec(context.Background(), `DROP TRIGGER IF EXISTS rob63_recusa_liberacao ON notas_fiscais`) //ignora:ok limpeza do teste
				_, _ = h.db.Sys.Exec(context.Background(), `DROP FUNCTION IF EXISTS rob63_recusa_liberacao()`)               //ignora:ok limpeza do teste
			})
			mal := novaNFe(t, c, x, nil)["id"].(string)
			r = c.do("POST", "/v1/fiscal/nfe/"+mal+"/emitir", nil)
			expect(t, r, 409)
			if !strings.Contains(string(r.Body), cs.frase) || !strings.Contains(string(r.Body), avisoReservaTeste) {
				t.Fatalf("com o banco recusando: %s", r.Body)
			}
			var n map[string]any
			c.do("GET", "/v1/fiscal/nfe/"+mal, nil).JSON(&n)
			if n["transmitindo"] != true {
				t.Fatalf("a reserva devia seguir de pé (vence sozinha): %v", n)
			}
		})
	}
}
