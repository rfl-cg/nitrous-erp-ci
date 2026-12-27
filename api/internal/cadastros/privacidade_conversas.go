package cadastros

import (
	"fmt"

	"nitrous/api/internal/platform/mensageria"
)

// sqlAnonimizarConversas monta o SQL que tira os dados pessoais das conversas da caixa de entrada de WhatsApp (msg_conversas) que
// casam com a condição e o texto de todas as mensagens delas. Contato, nome e prévia viram marcador (o contato fica único por conversa
// para não bater na chave única do canal) e a conversa sai da lista. $1 e, se a condição usar, $2 são parâmetros de quem chama.
func sqlAnonimizarConversas(cond string) string {
	return fmt.Sprintf(`WITH c AS (UPDATE msg_conversas SET nome = '%[1]s', previa = '', contato = 'anon-' || id::text, arquivada = true WHERE %[2]s RETURNING id)
		UPDATE msg_conversa_msgs SET texto = '%[1]s' WHERE conversa_id IN (SELECT id FROM c)`, MarcadorAnonimo, cond)
}

// sqlAnonimizarConversasDoTelefone cobre as conversas sem cadastro ligado: o contato é um telefone exclusivo do titular ($1 = telefones,
// $2 = id do titular; as já ligadas a ele são tratadas pelo mapa de pessoas).
var sqlAnonimizarConversasDoTelefone = sqlAnonimizarConversas(`contato = ANY($1) AND pessoa_id IS DISTINCT FROM $2`)

// sqlRelatorioConversas lista as mensagens das conversas do titular (ligadas ao cadastro ou ao telefone exclusivo dele); $1 = id, $2 = telefones.
const sqlRelatorioConversas = `SELECT m.direcao, m.tipo, m.texto, m.criado_em, coalesce(a.nome, '') AS arquivo FROM msg_conversa_msgs m JOIN msg_conversas c ON c.id = m.conversa_id
	LEFT JOIN anexos a ON a.entidade = '` + mensageria.EntidadeMidia + `' AND a.entidade_id = m.id WHERE c.pessoa_id = $1 OR c.contato = ANY($2) ORDER BY m.criado_em DESC LIMIT 500`
