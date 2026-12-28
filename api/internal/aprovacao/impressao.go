package aprovacao

// liberacao-57: a aprovação vale para o conteúdo que quem decidiu viu, em qualquer modo. A lista do que conta é uma só, no banco
// (app_partes_documento, migration 2170), e a conferência é esta: toda consulta que aceita uma aprovação usa sqlVale.

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// sqlVale diz se a aprovação «a.» ainda serve: o documento como está agora confere com o que foi aprovado e, se há prazo, dentro dele.
// Sem impressão só fica o pedido gravado pela versão anterior (durante a troca de versão): segue a regra de antes e vence em 72 horas.
func sqlVale(a string) string {
	return strings.ReplaceAll(`((a.fluxo IS NULL AND a.hash_alvo IS NULL AND coalesce(a.expira_em, coalesce(a.decidida_em, a.solicitada_em) + interval '72 hours') > now())
		OR (a.hash_alvo IS NOT NULL AND (a.fluxo IS NULL OR a.expira_em > now()) AND app_hash_confere(a.hash_alvo, a.tipo, a.alvo_id)))`, "a.", a)
}

// sqlMesmoJaLancado cobre o pagamento automático de uma compra cuja aprovação já foi usada no lançamento: trocar só os vencimentos
// (mesmo total, mesmo fornecedor e itens) refaz as contas sem pedir outra.
func sqlMesmoJaLancado(a string) string {
	return strings.ReplaceAll(`(a.consumida_em IS NOT NULL AND a.partes - 'parcelas' - 'condicao' = app_partes_documento(a.tipo, a.alvo_id) - 'parcelas' - 'condicao')`, "a.", a)
}

// partesDoDocumento são os nomes, nesta ordem, do que a mensagem diz que mudou.
var partesDoDocumento = []struct{ chave, nome string }{
	{"loja", "loja"}, {"fornecedor", "fornecedor"}, {"favorecido", "favorecido"}, {"cliente", "cliente"}, {"vendedor", "vendedor"},
	{"itens", "itens"}, {"valor", "valor"}, {"condicao", "condição de pagamento"}, {"parcelas", "parcelas"}, {"boleto", "código de barras"},
}

// O que fazer quando o documento mudou depois da aprovação. A recusa desfaz a gravação inteira: quem mudou e lançou de uma vez precisa
// gravar a mudança antes de pedir de novo.
const (
	pedirDeNovo         = "solicite a aprovação novamente."
	salveSemLancar      = "salve sem lançar, solicite a aprovação novamente e só então lance."
	salveSemConcretizar = "salve sem concretizar, solicite a aprovação novamente e só então concretize."
	voltarEmAberto      = "salve a compra numa situação em aberto, solicite a aprovação novamente e só então lance."
)

// Mudou diz o que mudou a quem perdeu a aprovação porque o documento é outro: o pedido mais recente foi aprovado, não foi usado e o
// conteúdo de agora difere. A frase vem sem o que fazer (quem chama completa); vazio = não é esse o caso.
func Mudou(ctx context.Context, tx pgx.Tx, alvo uuid.UUID, tipos ...Tipo) (string, error) {
	return mudou(ctx, tx, alvo, false, tipos...)
}

// mudou com gastas olha também a aprovação já usada: o pagamento automático de uma compra lançada se apoia na do lançamento.
func mudou(ctx context.Context, tx pgx.Tx, alvo uuid.UUID, gastas bool, tipos ...Tipo) (string, error) {
	nomes := make([]string, len(tipos))
	for i, t := range tipos {
		nomes[i] = string(t)
	}
	var tipo Tipo
	var antes, agora map[string]string
	err := tx.QueryRow(ctx, `SELECT tipo, CASE WHEN estado IN ('aprovada', 'invalidada', 'consumida') AND ($3 OR consumida_em IS NULL) THEN partes END,
			app_partes_documento(tipo, alvo_id) FROM aprovacoes WHERE alvo_id = $1 AND tipo = ANY($2) AND (hash_base IS NULL OR consumida_em IS NOT NULL) ORDER BY solicitada_em DESC, id DESC LIMIT 1`,
		alvo, nomes, gastas).Scan(&tipo, &antes, &agora)
	if err == pgx.ErrNoRows || err == nil && (len(antes) == 0 || len(agora) == 0) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	oque := oQueMudou(antes, agora)
	if oque == "" {
		return "", nil
	}
	doc := tipo.rotulo()
	if tipo == Pagamento { // o pedido de pagamento de uma compra é sobre a compra
		if _, compra := agora["fornecedor"]; compra {
			doc = Compra.rotulo()
		}
	}
	return fmt.Sprintf("%s mudou depois da aprovação (%s)", doc, oque), nil
}

// oQueMudou lista, em português, as partes que diferem («fornecedor e itens»); vazio = nada.
func oQueMudou(antes, agora map[string]string) string {
	var mudaram []string
	for _, p := range partesDoDocumento {
		if antes[p.chave] != agora[p.chave] {
			mudaram = append(mudaram, p.nome)
		}
	}
	if len(mudaram) < 2 {
		return strings.Join(mudaram, "")
	}
	return strings.Join(slices.Clip(mudaram[:len(mudaram)-1]), ", ") + " e " + mudaram[len(mudaram)-1]
}
