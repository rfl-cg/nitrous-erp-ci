package cadastros

// lgpd-59: o módulo de aprovações copia o nome do cliente ou do fornecedor para o texto do pedido e da alteração guardada. «pessoa_id» é
// de quem é o nome que ficaria no documento; «pessoa_antes_id», na troca, de quem sai. Valores, datas, quem pediu e decidiu e as
// impressões ficam (a aprovação segue valendo e auditável); o texto livre sai, como no histórico dos documentos.

// os nomes e o papel da troca, como «mudancas» os guarda: são os mesmos trechos escritos no texto do pedido
const (
	nomeQueSai   = `mudancas#>>'{pessoa,de}'`
	nomeQueEntra = `mudancas#>>'{pessoa,para}'`
	papelTrocado = `mudancas#>>'{pessoa,papel}'`
)

// sqlSemNomeQueEntra troca o nome de quem fica no documento, no texto «coluna»: o começo e o «de → para».
func sqlSemNomeQueEntra(coluna string) string {
	sem := `CASE WHEN starts_with(` + coluna + `, mudancas->>'quem') THEN '` + MarcadorAnonimo + `' || substr(` + coluna + `, length(mudancas->>'quem') + 1) ELSE ` + coluna + ` END`
	return `CASE WHEN mudancas->'pessoa' IS NULL THEN ` + sem + ` ELSE replace(` + sem + `, (` + nomeQueSai + `) || ' → ' || (` + nomeQueEntra + `), (` + nomeQueSai + `) || ' → ` + MarcadorAnonimo + `') END`
}

// sqlSemNomeQueSai troca o nome de quem saiu do documento.
func sqlSemNomeQueSai(coluna string) string {
	return `replace(` + coluna + `, (` + papelTrocado + `) || ' ' || (` + nomeQueSai + `) || ' → ', (` + papelTrocado + `) || ' ` + MarcadorAnonimo + ` → ')`
}

const (
	mudancasSemQuemEntra = `jsonb_set(jsonb_set(mudancas, '{quem}', to_jsonb('` + MarcadorAnonimo + `'::text), false), '{pessoa,para}', to_jsonb('` + MarcadorAnonimo + `'::text), false)`
	mudancasSemQuemSai   = `jsonb_set(mudancas, '{pessoa,de}', to_jsonb('` + MarcadorAnonimo + `'::text), false)`
	// motivo de quem pediu e de quem decidiu (o rejeitado exige um: fica o marcador). Na liberação no balcão o «motivo» são as regras
	// liberadas, texto do sistema: fica.
	semMotivos = `motivo_pedido = CASE WHEN canal_decisao = 'presencial' THEN motivo_pedido END, decisao_motivo = CASE WHEN decisao_motivo IS NULL THEN NULL ELSE '` + MarcadorAnonimo + `' END`

	aprovacaoNoRelatorio = `tipo, alvo_numero AS numero, valor, estado, solicitada_em, decidida_em`
	// na troca, o texto traz o nome da outra pessoa: a cópia do titular leva só o dele, e sem os motivos, que podem citá-la
	motivosNoRelatorio = `, CASE WHEN t.mudancas->'pessoa' IS NULL THEN t.motivo_pedido END AS motivo_pedido,
		CASE WHEN t.mudancas->'pessoa' IS NULL THEN t.decisao_motivo END AS decisao_motivo`
)

// tratamentosDeAprovacao entram no mapa de pessoas (privacidade_mapa.go).
var tratamentosDeAprovacao = map[string]tratamentoPrivacidade{
	"aprovacoes.pessoa_id": {
		Colunas: aprovacaoNoRelatorio + `, CASE WHEN t.mudancas->'pessoa' IS NULL THEN t.alvo_descricao ELSE t.mudancas->>'quem' END AS descricao` + motivosNoRelatorio, Ordem: `t.solicitada_em DESC`,
		Anonimizar: `UPDATE aprovacoes SET alvo_descricao = CASE WHEN coalesce(alvo_descricao, '') = '' THEN alvo_descricao WHEN mudancas IS NULL THEN '` + MarcadorAnonimo + `' ELSE ` + sqlSemNomeQueEntra("alvo_descricao") + ` END,
			mudancas = ` + mudancasSemQuemEntra + `, ` + semMotivos + ` WHERE pessoa_id = $1`},
	"aprovacoes.pessoa_antes_id": {
		Colunas: aprovacaoNoRelatorio + `, t.mudancas#>>'{pessoa,de}' AS descricao`, Ordem: `t.solicitada_em DESC`,
		Anonimizar: `UPDATE aprovacoes SET alvo_descricao = ` + sqlSemNomeQueSai("alvo_descricao") + `, mudancas = ` + mudancasSemQuemSai + `, ` + semMotivos + ` WHERE pessoa_antes_id = $1`},
	"aprovacao_propostas.pessoa_id": {
		Colunas: `tipo, numero, valor, criada_em, t.mudancas->>'quem' AS descricao`, Ordem: `t.criada_em DESC`,
		Anonimizar: `UPDATE aprovacao_propostas SET descricao = ` + sqlSemNomeQueEntra("descricao") + `, mudancas = ` + mudancasSemQuemEntra + ` WHERE pessoa_id = $1`},
	"aprovacao_propostas.pessoa_antes_id": {
		Colunas: `tipo, numero, valor, criada_em, t.mudancas#>>'{pessoa,de}' AS descricao`, Ordem: `t.criada_em DESC`,
		Anonimizar: `UPDATE aprovacao_propostas SET descricao = ` + sqlSemNomeQueSai("descricao") + `, mudancas = ` + mudancasSemQuemSai + ` WHERE pessoa_antes_id = $1`},
}
