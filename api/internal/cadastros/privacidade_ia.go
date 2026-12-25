package cadastros

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/db"
)

// Texto livre das conversas e ações do assistente de IA e dos pedidos do MCP pode citar a pessoa (id, nome, documento, telefone,
// e-mail). Não há FK: a busca é por id nos argumentos e por texto dentro da empresa (RLS). Texto ambíguo (um nome igual de outra
// pessoa) também é apagado: errar para o lado de apagar (revisão H-A, decisão do Rafael).

const minimoTermoBusca = 4

// termosDaPessoa são os trechos que identificam a pessoa em texto livre, já no formato de LIKE (escapado).
func termosDaPessoa(p Pessoa, tels []string) []string {
	cru := []string{p.ID.String(), p.Nome, p.RazaoSocial, p.Documento, p.DocumentoFormatado, p.Email, p.Telefone, p.Celular}
	cru = append(cru, contatosValores(p.Contatos)...)
	cru = append(cru, tels...)
	vistos := map[string]bool{}
	var out []string
	for _, t := range cru {
		t = strings.ToLower(strings.TrimSpace(t))
		if len(t) < minimoTermoBusca || vistos[t] {
			continue
		}
		vistos[t] = true
		out = append(out, db.Contem(t))
	}
	return out
}

const (
	// ids das ações da IA que citam a pessoa; $1 = padrões (LIKE)
	sqlIAAcoesDaPessoa = `SELECT id FROM ia_acoes WHERE argumentos::text ILIKE ANY($1) OR cartao::text ILIKE ANY($1)
		OR coalesce(resultado::text, '') ILIKE ANY($1) OR coalesce(erro, '') ILIKE ANY($1)`
	// conversas: alguma mensagem, o título ou uma ação da conversa cita a pessoa
	sqlIAConversasDaPessoa = `SELECT id FROM ia_conversas WHERE titulo ILIKE ANY($1)
		OR id IN (SELECT conversa_id FROM ia_mensagens WHERE conteudo ILIKE ANY($1) OR ferramentas::text ILIKE ANY($1))
		OR id IN (SELECT conversa_id FROM ia_acoes WHERE conversa_id IS NOT NULL AND (argumentos::text ILIKE ANY($1) OR cartao::text ILIKE ANY($1)))`
	sqlMCPPedidosDaPessoa = `SELECT id FROM mcp_aprovacoes WHERE titulo ILIKE ANY($1) OR resumo ILIKE ANY($1) OR argumentos::text ILIKE ANY($1)
		OR detalhes::text ILIKE ANY($1) OR coalesce(justificativa, '') ILIKE ANY($1) OR coalesce(resultado::text, '') ILIKE ANY($1)
		OR coalesce(erro_execucao, '') ILIKE ANY($1) OR coalesce(decisao_motivo, '') ILIKE ANY($1)`
)

// auditadosPorTexto: entidades do histórico cujos ids vêm da busca por texto; $4 = padrões (LIKE). Os ids da agenda e da visita vêm do vínculo.
var auditadosPorTexto = map[string]string{
	"ia_acao":    sqlIAAcoesDaPessoa,
	"mcp_pedido": sqlMCPPedidosDaPessoa,
}

// anonimizarIA apaga o texto de conversas, ações e pedidos do MCP que citam a pessoa; devolve as contagens (uma por tabela).
func anonimizarIA(ctx context.Context, tx pgx.Tx, p Pessoa, tels []string, conta func(string, int64)) error {
	termos := termosDaPessoa(p, tels)
	if len(termos) == 0 {
		return nil
	}
	const marca = `{"anonimizado": true}`
	tag, err := tx.Exec(ctx, `UPDATE ia_mensagens SET conteudo = $2, ferramentas = '[]' WHERE conversa_id IN (`+sqlIAConversasDaPessoa+`)`, termos, MarcadorAnonimo)
	if err != nil {
		return err
	}
	conta("ia_mensagens", tag.RowsAffected())
	tag, err = tx.Exec(ctx, `UPDATE ia_conversas SET titulo = $2 WHERE id IN (`+sqlIAConversasDaPessoa+`)`, termos, MarcadorAnonimo)
	if err != nil {
		return err
	}
	conta("ia_conversas", tag.RowsAffected())
	tag, err = tx.Exec(ctx, `UPDATE ia_acoes SET argumentos = '`+marca+`'::jsonb, cartao = '`+marca+`'::jsonb, resultado = NULL, erro = NULL
		WHERE id IN (`+sqlIAAcoesDaPessoa+`) OR conversa_id IN (`+sqlIAConversasDaPessoa+`)`, termos)
	if err != nil {
		return err
	}
	conta("ia_acoes", tag.RowsAffected())
	tag, err = tx.Exec(ctx, `UPDATE mcp_aprovacoes SET titulo = $2, resumo = '', argumentos = '`+marca+`'::jsonb, detalhes = '[]'::jsonb, justificativa = NULL,
		decisao_motivo = CASE WHEN decisao_motivo IS NULL THEN NULL ELSE $2 END, resultado = NULL, erro_execucao = NULL, hash_pedido = hash_pedido || ':' || id::text
		WHERE id IN (`+sqlMCPPedidosDaPessoa+`)`, termos, MarcadorAnonimo)
	if err != nil {
		return err
	}
	conta("mcp_aprovacoes", tag.RowsAffected())
	return nil
}
