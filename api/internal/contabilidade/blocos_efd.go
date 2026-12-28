package contabilidade

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/contabilidade/sped"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
)

// estoqueEscriturado monta o K200 (chave fiscal_lojas.efd_bloco_k): o saldo de cada produto da loja no último dia do período. O
// produto entra no 0200 com a unidade de controle do estoque, que é a que o Guia manda no K200 (0200, UNID_INV), mesmo que uma
// nota do mês o tenha trazido em outra (Validar avisa do 0220).
func estoqueEscriturado(ctx context.Context, tx pgx.Tx, loja uuid.UUID, fim time.Time, prods map[string]sped.Produto) (*sped.EstoqueEscriturado, []sped.PendenciaSPED, error) {
	saldos, avisos, err := saldosNaData(ctx, tx, loja, fim)
	if err != nil {
		return nil, nil, err
	}
	out := &sped.EstoqueEscriturado{}
	for _, x := range saldos { // saldo zero já ficou de fora: o Guia o dispensa
		if x.cod == "" {
			out.SemCodigo++
			continue
		}
		out.Itens = append(out.Itens, sped.ItemEstoque{Cod: x.cod, Unid: x.unid, Qtd: x.qtd})
		if !x.qtd.IsPositive() {
			continue // só avisa: não vai ao K200 nem acrescenta 0200
		}
		p, ok := prods[x.cod]
		if !ok {
			p = x.produto()
			// Guia 3.2.3, 0200, campo 08: para quem não é indústria, o NCM só é obrigatório no item importado (origem 1, 2, 6 e 7)
			// ou sujeito à substituição tributária (aqui, o que tem CEST); o que também está num documento ou no H010 segue a regra deles.
			p.NCMDispensavel = !slices.Contains([]int{1, 2, 6, 7}, x.origem) && p.CEST == ""
		} else if p.Tipo != "" {
			p.Tipo = "" // tem estoque: é mercadoria
		}
		p.Unid = x.unid
		prods[x.cod] = p
	}
	if !fim.Before(br.HojeEm(fim.Location())) {
		avisos = append(avisos, sped.PendenciaSPED{Gravidade: sped.Aviso, Codigo: "k200_mes_aberto", Texto: "O mês não terminou: o K200 foi gerado com o saldo atual. Gere novamente depois do último dia."})
	}
	return out, avisos, nil
}

// avisosDoFrete junta os sinais de CT-e que o sistema tem além do modFrete da NF-e (este é conferido em sped.Validar): compra com
// frete fora do total (pago à parte, a quem transportou) e CT-e que chegou pelo e-mail de XML, que ainda não é importado.
func avisosDoFrete(ctx context.Context, tx pgx.Tx, loja uuid.UUID, ini, fim time.Time) ([]sped.PendenciaSPED, error) {
	de, ate := ini.Format("2006-01-02"), fim.Format("2006-01-02")
	var compras, ctes int
	if err := tx.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM compras WHERE loja_id = $1 AND deleted_at IS NULL AND frete > 0 AND NOT frete_soma AND data_emissao >= $2::date AND data_emissao <= $3::date),
			(SELECT count(*) FROM entrada_xml_mensagens m, jsonb_array_elements(m.detalhes) d WHERE m.loja_id = $1 AND d->>'tipo' = 'cte'
				AND m.recebida_em >= $2::date::timestamp AT TIME ZONE 'America/Sao_Paulo' AND m.recebida_em < ($3::date + 1)::timestamp AT TIME ZONE 'America/Sao_Paulo')`,
		loja, de, ate).Scan(&compras, &ctes); err != nil {
		return nil, err
	}
	var out []sped.PendenciaSPED
	if compras > 0 {
		out = append(out, sped.PendenciaSPED{Gravidade: sped.Aviso, Codigo: "frete_compra_sem_cte",
			Texto: texto.Plural(compras, "compra", "compras") + " do mês com frete pago à parte (fora do total): o CT-e não entra no arquivo (bloco D vazio). Escriture o D100/D190 e o crédito do frete no PVA."})
	}
	if ctes > 0 {
		out = append(out, sped.PendenciaSPED{Gravidade: sped.Aviso, Codigo: "cte_recebido",
			Texto: texto.Plural(ctes, "CT-e foi recebido", "CT-e foram recebidos") + " pelo e-mail de XML no mês. O sistema não importa CT-e: escriture no PVA os que forem da loja (D100/D190)."})
	}
	return out, nil
}
