package app_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"nitrous/api/internal/platform/eventos"
)

type noPlano struct {
	Tipo   string    `json:"Node Type"`
	Indice string    `json:"Index Name"`
	Filhos []noPlano `json:"Plans"`
}

// caminhoAte devolve os tipos de nó da raiz até o que usa o índice.
func caminhoAte(n noPlano, indice string) []string {
	if n.Indice == indice {
		return []string{n.Tipo}
	}
	for _, f := range n.Filhos {
		if c := caminhoAte(f, indice); c != nil {
			return append([]string{n.Tipo}, c...)
		}
	}
	return nil
}

// Com fila grande, o despachante lê as entregas vencidas pelo índice, na ordem, e para no tamanho do lote: nada de ordenar tudo.
func TestEventosReservaUsaIndiceSemOrdenarTudo(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Loja Eventos Plano")
	tid := tenantDe(t, h, email)
	preparaEventos(t, h, nil)
	ctx := context.Background()
	h.sysExec(t, `WITH e AS (
			INSERT INTO eventos (id, tenant_id, tipo, versao, agregado, agregado_id, canal, carga, ocorrido_em, distribuido_em)
			SELECT gen_random_uuid(), $1, 'venda.criada', 1, 'venda', gen_random_uuid(), 'api', '{}', now(), now() FROM generate_series(1, 30000)
			RETURNING id, tenant_id, seq, agregado, agregado_id)
		INSERT INTO evento_entregas (tenant_id, evento_id, consumidor, seq, agregado, agregado_id, proxima_em)
		SELECT tenant_id, id, 'teste', seq, agregado, agregado_id, now() - interval '1 hour' FROM e`, tid)
	h.sysExec(t, `ANALYZE evento_entregas`)
	h.sysExec(t, `ANALYZE eventos`)
	var bruto []byte
	if err := h.db.Sys.QueryRow(ctx, `EXPLAIN (FORMAT JSON) `+eventos.SQLReservar, []string{"teste"}, 20, "60000 milliseconds").Scan(&bruto); err != nil {
		t.Fatal(err)
	}
	var plano []struct {
		Plan noPlano `json:"Plan"`
	}
	if err := json.Unmarshal(bruto, &plano); err != nil {
		t.Fatal(err)
	}
	caminho := caminhoAte(plano[0].Plan, "evento_entregas_vencidas")
	i := slices.Index(caminho, "Limit")
	if caminho == nil || i < 0 || slices.Contains(caminho[i:], "Sort") || slices.Contains(caminho[i:], "Incremental Sort") {
		t.Fatalf("o plano deveria ler pelo índice sem ordenar antes do limite: %v\n%s", caminho, bruto)
	}
}
