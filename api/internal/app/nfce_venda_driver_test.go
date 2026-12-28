package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"

	"nitrous/api/internal/platform/br"
)

// vendasPorChave guarda a venda de cada chave de cenário: repetir a chave retoma a mesma venda.
var vendasPorChave sync.Map

// Mesmo critério do Fiscal para "a nota da venda" e para o DANFE público (fiscal/notas/contingencia.go e emissao_danfe.go).
const (
	notaAtivaDaVenda = `n.deleted_at IS NULL AND n.status <> 'cancelada' AND (n.contingencia_substituta_id IS NULL OR (n.status='autorizada' AND EXISTS(SELECT 1 FROM notas_fiscais s WHERE s.id=n.contingencia_substituta_id AND s.status='cancelada')))`
	danfeAberto      = `(status IN ('autorizada','cancelada','denegada') OR (forma_emissao=9 AND status IN ('rascunho','rejeitada') AND contingencia_em IS NOT NULL AND xml IS NOT NULL))`
)

// vendaNFCe cria a venda à vista (uma por chave) e gera e emite a NFC-e dela pela API do Fiscal, o mesmo caminho de
// "gerar a NFC-e de uma venda". Repetir a chave retoma a venda e a nota que já existem (consulta ou emite de novo).
// Devolve o que o teste precisa conferir: id da venda, token do DANFE aberto e o aviso da emissão.
func vendaNFCe(t *testing.T, h *harness, c *client, x cenarioFiscal, in map[string]any) resp {
	t.Helper()
	ctx := context.Background()
	chave := t.Name() + "|" + in["chave"].(string)
	var venda string
	if v, ok := vendasPorChave.Load(chave); ok {
		venda = v.(string)
	} else {
		pg := in["pagamentos"].([]map[string]any)[0]
		// a venda exige cliente: um consumidor sem documento, que sai na NFC-e como consumidor não identificado
		cons := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Consumidor final"})
		expect(t, cons, 201)
		r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": cons.M()["id"], "data": br.Hoje(), "itens": in["itens"], "condicao": "avista",
			// 15,60 é o preço de venda do arroz no cenário fiscal (tabela de preço), igual ao total da venda
			"parcelas": []map[string]any{{"vencimento": br.Hoje(), "valor": "15,60", "forma_id": pg["forma_id"]}}})
		expect(t, r, 201)
		venda = r.M()["id"].(string)
		vendasPorChave.Store(chave, venda)
	}

	var id, status, token string
	var forma int
	ativa := func() error {
		err := h.db.Sys.QueryRow(ctx, `SELECT n.id::text, n.status, n.forma_emissao::int FROM notas_fiscais n WHERE n.pedido_id=$1 AND n.modelo=65 AND `+notaAtivaDaVenda+` LIMIT 1`,
			venda).Scan(&id, &status, &forma)
		if err == nil { // o token não fica em claro na linha (LINK-01): vem pela API
			token, _ = c.do("GET", "/v1/fiscal/nfce/"+id, nil).M()["token"].(string)
		}
		return err
	}
	aviso := ""
	if ativa() != nil {
		g := c.do("POST", "/v1/fiscal/nfce/de-venda", map[string]any{"pedido_id": venda})
		if g.Status != 201 {
			if err := ativa(); err != nil {
				aviso = "NFC-e não gerada: " + string(g.Body)
			}
		} else {
			id, status, token, forma = g.M()["id"].(string), g.M()["status"].(string), g.M()["token"].(string), int(g.M()["forma_emissao"].(float64))
		}
	}
	if aviso == "" {
		switch {
		case forma == 9 && status == "rascunho":
			aviso = "EMITIDA EM CONTINGÊNCIA. Transmissão pendente; prazo de 24 horas."
		case status == "autorizada":
		case status != "rascunho" && status != "rejeitada":
			aviso = "Confira a situação da NFC-e em Fiscal."
		default:
			e := c.do("POST", "/v1/fiscal/nfce/"+id+"/emitir", nil)
			if e.Status != 200 {
				aviso = "NFC-e pendente: " + string(e.Body)
				break
			}
			n := e.M()
			token = n["token"].(string)
			switch {
			case n["forma_emissao"] == float64(9) && n["status"] == "rascunho":
				aviso = "EMITIDA EM CONTINGÊNCIA. Transmissão pendente; prazo de 24 horas."
			case n["status"] != "autorizada":
				aviso = fmt.Sprintf("NFC-e %v: %v", n["status"], n["motivo"])
			}
		}
	}
	out := map[string]any{"id": venda, "nfce_token": nil, "aviso_fiscal": nil}
	if aviso != "" {
		out["aviso_fiscal"] = aviso
	}
	if token != "" {
		var aberto string
		if h.db.Sys.QueryRow(ctx, `SELECT $1::text FROM notas_fiscais n JOIN links_publicos l ON l.nota_id = n.id
			WHERE l.token_hash = encode(sha256(convert_to($1, 'UTF8')), 'hex') AND l.revogado_em IS NULL AND n.deleted_at IS NULL AND `+danfeAberto, token).Scan(&aberto) == nil {
			out["nfce_token"] = aberto
		}
	}
	b, _ := json.Marshal(out)
	return resp{Status: 201, Body: b}
}
