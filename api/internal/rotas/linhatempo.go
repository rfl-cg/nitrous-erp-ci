package rotas

import (
	"context"
	"encoding/base64"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/perms"
)

// CRM-G01: a linha do tempo única do cliente. Não há tabela nova: cada «provedor» é uma consulta de leitura (índices por cliente, LIMIT por
// provedor) nas tabelas de origem, e o service junta tudo por data. Cada provedor confere a permissão da tela de origem e o escopo de
// lojas, e o CRM de campo (visitas, oportunidades, execução) segue a regra da fase 1: quem não tem rotas.ver nem rotas.editar só vê o próprio.
// O cursor é (quando, chave): a chave é estável e única, então a página seguinte nunca repete nem perde item, mesmo com empate de horário.

// Tipos da linha do tempo (filtro «tipos»).
const (
	LTVendas        = "vendas"
	LTFiscal        = "fiscal"
	LTFinanceiro    = "financeiro"
	LTVisitas       = "visitas"
	LTOportunidades = "oportunidades"
	LTExecucao      = "execucao"
	LTAgenda        = "agenda"
	LTMensagens     = "mensagens"
	LTNotas         = "notas"

	ltPadrao = 30
	ltMaximo = 100
)

// TipoLinhaTempo é um filtro oferecido à pessoa (só os tipos que ela pode ver).
type TipoLinhaTempo struct {
	Chave  string `json:"chave" enum:"vendas,fiscal,financeiro,visitas,oportunidades,execucao,agenda,mensagens,notas"`
	Rotulo string `json:"rotulo"`
}

var rotulosLT = []TipoLinhaTempo{
	{LTVendas, "Orçamentos e vendas"},
	{LTFiscal, "Notas fiscais"},
	{LTFinanceiro, "Títulos"},
	{LTVisitas, "Visitas"},
	{LTOportunidades, "Oportunidades"},
	{LTExecucao, "Execução no ponto de venda"},
	{LTAgenda, "Agenda"},
	{LTMensagens, "Mensagens e envios"},
	{LTNotas, "Anotações"},
}

// FiltroLinhaTempo são os filtros da linha do tempo (compartilhado pelo HTTP e pelo MCP).
type FiltroLinhaTempo struct {
	Tipos  string `query:"tipos" doc:"Tipos separados por vírgula: vendas, fiscal, financeiro, visitas, oportunidades, execucao, agenda, mensagens, notas (vazio: todos os permitidos ao usuário)"`
	De     string `query:"de" doc:"Primeiro dia (AAAA-MM-DD, Brasília)"`
	Ate    string `query:"ate" doc:"Último dia, inclusive (AAAA-MM-DD)"`
	Cursor string `query:"cursor" doc:"«proximo_cursor» da página anterior"`
	Limite int    `query:"limite" minimum:"0" maximum:"100" doc:"Itens por página (padrão 30, no máximo 100)"`
}

// ItemLinhaTempo é um fato do cliente. Sem telefone, e-mail nem coordenadas.
type ItemLinhaTempo struct {
	ID      string    `json:"id" doc:"Chave estável e única do fato"`
	Tipo    string    `json:"tipo" enum:"vendas,fiscal,financeiro,visitas,oportunidades,execucao,agenda,mensagens,notas"`
	Evento  string    `json:"evento" doc:"O que aconteceu (criado, autorizada, pago, checkin, mover…)"`
	Titulo  string    `json:"titulo"`
	Detalhe string    `json:"detalhe"`
	Tom     string    `json:"tom" enum:"neutro,ok,aviso,perigo"`
	Autor   string    `json:"autor" doc:"Responsável, quando identificado"`
	Valor   *string   `json:"valor" doc:"Valor em reais (decimal), quando o fato tem"`
	Quando  time.Time `json:"quando"`
	Link    string    `json:"link" doc:"Caminho na web do registro de origem (vazio se não houver tela)"`
}

// PaginaLinhaTempo é uma página da linha do tempo, do mais recente para o mais antigo.
type PaginaLinhaTempo struct {
	Itens            []ItemLinhaTempo `json:"itens"`
	ProximoCursor    string           `json:"proximo_cursor" doc:"Vazio na última página"`
	TiposDisponiveis []TipoLinhaTempo `json:"tipos_disponiveis" doc:"Os tipos que você tem permissão para ver"`
}

// ltq acumula os argumentos de uma consulta (db.Condicoes: Param devolve o `$n`). $1..$6 são fixos: cliente, cursor (quando, chave), de,
// ate (exclusivo) e limite.
type ltq = db.Condicoes

// ltCtx reúne o que cada provedor precisa saber de quem pergunta.
type ltCtx struct {
	hoje      string
	lojas     []uuid.UUID
	restrito  bool
	orc, ven  bool       // vendas.orcamentos.ver / vendas.vendas.ver
	receber   bool       // financeiro.receber.ver
	fiscal    bool       // fiscal.notas.ver
	canais    bool       // config.canais(.ver): a fila de mensagens
	semDivida bool       // sem o crédito: a fila sai sem as mensagens de cobrança e de boleto, que levam o valor devido
	agenda    bool       // agenda.ver
	equipe    bool       // agenda.equipe.ver
	crm       bool       // rotas.visitar|ver|editar
	proprio   *uuid.UUID // não nulo: só o que é do próprio vendedor (CRM de campo)
	userID    uuid.UUID
	telefones []string
}

func temAlguma(ctx context.Context, perm string) bool { return acesso.PodeAcao(ctx, perm) }

// lojaCond devolve a condição de loja da coluna (verdadeira quando a pessoa enxerga todas as lojas).
func (c *ltCtx) lojaCond(q *ltq, col string, ph *string) string {
	if !c.restrito {
		return "TRUE"
	}
	if *ph == "" {
		*ph = q.Param(c.lojas)
	}
	return col + " = ANY(" + *ph + ")"
}

func booleano(b bool) string {
	if b {
		return "TRUE"
	}
	return "FALSE"
}

// pedidos escopo: etapa permitida e loja.
func (c *ltCtx) pedEscopo(q *ltq, ph *string) string {
	return "((p.etapa = 'orcamento' AND " + booleano(c.orc) + ") OR (p.etapa = 'venda' AND " + booleano(c.ven) + ")) AND p.deleted_at IS NULL AND " + c.lojaCond(q, "p.loja_id", ph)
}

const (
	ltCols      = "quando, chave, evento, titulo, detalhe, tom, autor, valor, link"
	ltPedRotulo = "CASE p.etapa WHEN 'venda' THEN 'Venda nº ' || coalesce(p.numero_venda, 0) ELSE 'Orçamento nº ' || coalesce(p.numero_orcamento, 0) END"
	ltPedLink   = "'/' || CASE p.etapa WHEN 'venda' THEN 'vendas' ELSE 'orcamentos' END || '/' || p.id"
	ltNota      = "CASE n.modelo WHEN 65 THEN 'NFC-e' ELSE 'NF-e' END || ' nº ' || n.numero"
	ltNotaLink  = "'/fiscal/' || CASE n.modelo WHEN 65 THEN 'nfce' ELSE 'nfe' END || '/' || n.id"
)

// ramos devolve as consultas (todas com as colunas de ltCols) de um tipo, ou nenhuma quando a pessoa não pode ver o tipo.
func (c *ltCtx) ramos(q *ltq, tipo string) []string {
	var lj string // placeholder das lojas, criado só se algum ramo precisar
	switch tipo {
	case LTVendas:
		if !c.orc && !c.ven {
			return nil
		}
		esc := c.pedEscopo(q, &lj)
		return []string{
			`SELECT p.created_at AS quando, 'v-criado:' || p.id AS chave, 'criado' AS evento,
				CASE WHEN p.numero_orcamento IS NOT NULL THEN 'Orçamento nº ' || p.numero_orcamento || ' criado' ELSE 'Venda nº ' || coalesce(p.numero_venda, 0) || ' criada' END AS titulo,
				'' AS detalhe, 'neutro' AS tom, coalesce((SELECT u.nome FROM users u WHERE u.id = p.created_by), '') AS autor, p.total AS valor, ` + ltPedLink + ` AS link
			FROM pedidos p WHERE p.cliente_id = $1 AND ` + esc,
			`SELECT a.created_at, 'v-aud:' || a.id, a.acao,
				CASE a.acao WHEN 'situacao_alterada' THEN ` + ltPedRotulo + ` || ': situação alterada'
					WHEN 'venda_gerada' THEN 'Orçamento convertido em venda'
					WHEN 'assinado' THEN ` + ltPedRotulo + ` || ' assinado pelo cliente'
					WHEN 'motivo_perda' THEN 'Orçamento perdido'
					ELSE 'Devolução registrada' END,
				CASE a.acao WHEN 'situacao_alterada' THEN coalesce(a.dados->>'de', '') || ' → ' || coalesce(a.dados->>'para', '')
					WHEN 'venda_gerada' THEN 'Venda nº ' || coalesce(a.dados->>'numero_venda', '')
					WHEN 'motivo_perda' THEN coalesce((SELECT m.nome FROM motivos_perda m WHERE m.id::text = a.dados->>'motivo_id'), '')
					WHEN 'devolucao_registrada' THEN 'Devolução ' || coalesce(a.dados->>'devolucao', '')
					ELSE '' END,
				CASE WHEN a.acao = 'motivo_perda' OR lower(coalesce(a.dados->>'para', '')) LIKE '%cancel%' THEN 'perigo'
					WHEN a.acao IN ('venda_gerada', 'assinado') OR lower(coalesce(a.dados->>'para', '')) LIKE 'fatur%' THEN 'ok'
					WHEN a.acao = 'devolucao_registrada' THEN 'aviso' ELSE 'neutro' END,
				coalesce(a.ator_nome, ''),
				CASE WHEN a.acao = 'devolucao_registrada' AND a.dados->>'valor' ~ '^-?[0-9]+(\.[0-9]+)?$' THEN (a.dados->>'valor')::numeric END,
				` + ltPedLink + `
			FROM audit_log a JOIN pedidos p ON p.id = a.entidade_id
			WHERE a.entidade = 'pedido' AND a.acao IN ('situacao_alterada', 'venda_gerada', 'assinado', 'motivo_perda', 'devolucao_registrada') AND p.cliente_id = $1 AND ` + esc,
			// CRM-G12: cada sessão que abriu o link da proposta (o contador idempotente fica em pedido_aberturas)
			`SELECT ab.primeira_em, 'v-visto:' || ab.id, 'visto', 'Cliente abriu o orçamento nº ' || coalesce(p.numero_orcamento, 0),
				CASE ab.dispositivo WHEN 'celular' THEN 'Pelo celular' WHEN 'tablet' THEN 'Pelo tablet' WHEN 'computador' THEN 'Pelo computador' ELSE '' END,
				'ok', '', NULL::numeric, ` + ltPedLink + `
			FROM pedido_aberturas ab JOIN pedidos p ON p.id = ab.pedido_id WHERE p.numero_orcamento IS NOT NULL AND p.cliente_id = $1 AND ` + esc,
		}
	case LTFiscal:
		if !c.fiscal {
			return nil
		}
		lc := c.lojaCond(q, "n.loja_id", &lj)
		return []string{
			`SELECT n.autorizada_em AS quando, 'f-aut:' || n.id AS chave, 'autorizada' AS evento, ` + ltNota + ` || ' autorizada' AS titulo,
				coalesce(n.natureza_nome, '') AS detalhe, 'ok' AS tom, '' AS autor, n.total AS valor, ` + ltNotaLink + ` AS link
			FROM notas_fiscais n WHERE n.destinatario_id = $1 AND n.deleted_at IS NULL AND n.autorizada_em IS NOT NULL AND ` + lc,
			`SELECT n.updated_at, 'f-rej:' || n.id, n.status, ` + ltNota + ` || CASE n.status WHEN 'denegada' THEN ' denegada' ELSE ' rejeitada' END,
				coalesce(n.motivo, ''), 'perigo', '', n.total, ` + ltNotaLink + `
			FROM notas_fiscais n WHERE n.destinatario_id = $1 AND n.deleted_at IS NULL AND n.status IN ('rejeitada', 'denegada') AND ` + lc,
			`SELECT e.created_at, 'f-ev:' || e.id, e.tipo, ` + ltNota + ` || CASE e.tipo WHEN 'cancelamento' THEN ' cancelada' ELSE ': carta de correção' END,
				CASE e.tipo WHEN 'cancelamento' THEN coalesce(nullif(e.motivo, ''), e.texto) ELSE left(e.texto, 160) END,
				CASE e.tipo WHEN 'cancelamento' THEN 'perigo' ELSE 'neutro' END, coalesce(e.ator_nome, ''), n.total, ` + ltNotaLink + `
			FROM nota_eventos e JOIN notas_fiscais n ON n.id = e.nota_id
			WHERE n.destinatario_id = $1 AND n.deleted_at IS NULL AND e.status = 'registrado' AND ` + lc,
		}
	case LTFinanceiro:
		if !c.receber {
			return nil
		}
		lc := c.lojaCond(q, "l.loja_id", &lj)
		hoje := q.Param(dataDe(c.hoje))
		base := ` WHERE l.pessoa_id = $1 AND l.tipo = 'receber' AND l.deleted_at IS NULL AND l.cancelado_em IS NULL AND ` + lc
		link := `'/financeiro/contas-a-receber/' || l.id`
		return []string{
			`SELECT l.created_at AS quando, 'fin-emi:' || l.id AS chave, 'emitido' AS evento, 'Título nº ' || l.numero || ' emitido' AS titulo,
				coalesce(nullif(l.descricao, ''), '') || ' · vence em ' || to_char(l.vencimento, 'DD/MM/YYYY') AS detalhe, 'neutro' AS tom, '' AS autor, l.valor AS valor, ` + link + ` AS link
			FROM lancamentos l` + base,
			`SELECT b.created_at, 'fin-pago:' || b.id, 'pago', 'Recebimento do título nº ' || l.numero,
				'Em ' || to_char(b.data, 'DD/MM/YYYY'), 'ok', '', b.valor, ` + link + `
			FROM lancamento_baixas b JOIN lancamentos l ON l.id = b.lancamento_id` + base + ` AND b.estornada_em IS NULL`,
			`SELECT ((l.vencimento + 1)::timestamp AT TIME ZONE 'America/Sao_Paulo'), 'fin-venc:' || l.id, 'vencido', 'Título nº ' || l.numero || ' venceu',
				'Venceu em ' || to_char(l.vencimento, 'DD/MM/YYYY') || CASE WHEN sf.quitado THEN ' e foi pago com atraso' ELSE ' e continua em aberto' END, 'perigo', '', greatest(l.valor + l.juros - l.desconto - l.valor_pago, 0), ` + link + `
			FROM lancamentos l JOIN situacoes_financeiro sf ON sf.id = l.situacao_id` + base + `
				AND ((NOT sf.quitado AND l.vencimento < ` + hoje + `::date) OR l.data_baixa > l.vencimento)`,
		}
	case LTVisitas:
		if !c.crm {
			return nil
		}
		prop := "TRUE"
		if c.proprio != nil {
			prop = "v.vendedor_id = " + q.Param(*c.proprio)
		}
		base := ` FROM visitas v JOIN funcionarios f ON f.id = v.vendedor_id WHERE v.pessoa_id = $1 AND ` + prop + ` AND ` + c.lojaCond(q, "v.loja_id", &lj)
		return []string{
			`SELECT v.checkin_em AS quando, 'vi-in:' || v.id AS chave, 'checkin' AS evento, 'Check-in da visita' AS titulo,
				CASE v.status WHEN 'contestada' THEN 'Check-in contestado (fora do raio ou sem localização por GPS)' ELSE '' END AS detalhe, 'neutro' AS tom,
				f.nome AS autor, NULL::numeric AS valor, '/vendas/rotas-visita' AS link` + base,
			`SELECT v.checkout_em, 'vi-out:' || v.id, 'checkout', 'Visita concluída',
				CASE v.resultado WHEN 'pedido' THEN 'Resultado: pedido' WHEN 'sem_pedido' THEN 'Resultado: sem pedido' || CASE WHEN v.motivo_sem_pedido <> '' THEN ' (' || v.motivo_sem_pedido || ')' ELSE '' END ELSE 'Resultado: ' || v.resultado END
					|| CASE WHEN v.duracao_s IS NOT NULL THEN ' · ' || ((v.duracao_s + 30) / 60) || ' min' ELSE '' END
					|| CASE WHEN v.nota <> '' THEN ' · ' || left(v.nota, 160) ELSE '' END,
				CASE v.resultado WHEN 'pedido' THEN 'ok' ELSE 'neutro' END, f.nome, NULL::numeric, '/vendas/rotas-visita'` + base + ` AND v.checkout_em IS NOT NULL`,
		}
	case LTOportunidades:
		if !c.crm {
			return nil
		}
		prop := "TRUE"
		if c.proprio != nil {
			prop = "o.vendedor_id = " + q.Param(*c.proprio)
		}
		base := ` FROM crm_oportunidades o JOIN funcionarios f ON f.id = o.vendedor_id WHERE o.pessoa_id = $1 AND o.deleted_at IS NULL AND ` + prop
		const link = `'/vendas/crm-campo'`
		return []string{
			`SELECT o.created_at AS quando, 'op-nova:' || o.id AS chave, 'criada' AS evento, 'Oportunidade criada' AS titulo, o.titulo AS detalhe, 'neutro' AS tom,
				f.nome AS autor, o.valor AS valor, ` + link + ` AS link` + base,
			`SELECT a.created_at, 'op-mov:' || a.id, 'mover', 'Oportunidade movida de etapa',
				o.titulo || ': ' || coalesce(a.dados->>'de', '') || ' → ' || coalesce(a.dados->>'para', ''), 'neutro', coalesce(a.ator_nome, ''), o.valor, ` + link + `
			FROM audit_log a JOIN crm_oportunidades o ON o.id = a.entidade_id
			WHERE a.entidade = 'crm_oportunidades' AND a.acao = 'mover' AND o.pessoa_id = $1 AND o.deleted_at IS NULL AND ` + prop + `
				AND NOT EXISTS (SELECT 1 FROM crm_oport_etapas e WHERE e.nome = a.dados->>'para' AND e.tipo <> 'aberta')`,
			`SELECT o.ganha_em, 'op-ganha:' || o.id, 'ganha', 'Oportunidade ganha', o.titulo, 'ok', f.nome, o.valor, ` + link + base + ` AND o.ganha_em IS NOT NULL`,
			`SELECT o.perdida_em, 'op-perdida:' || o.id, 'perdida', 'Oportunidade perdida',
				o.titulo || coalesce(' · ' || (SELECT m.nome FROM motivos_perda m WHERE m.id = o.motivo_perda_id), '') || CASE WHEN o.perda_obs <> '' THEN ' · ' || left(o.perda_obs, 160) ELSE '' END,
				'perigo', f.nome, o.valor, ` + link + base + ` AND o.perdida_em IS NOT NULL`,
		}
	case LTExecucao:
		if !c.crm {
			return nil
		}
		prop := "TRUE"
		if c.proprio != nil {
			prop = "x.vendedor_id = " + q.Param(*c.proprio)
		}
		return []string{
			`SELECT x.concluida_em AS quando, 'ex:' || x.id AS chave, 'concluida' AS evento, 'Execução no ponto de venda: ' || cp.nome AS titulo,
				CASE WHEN x.ausentes > 0 THEN x.ausentes || ' item(ns) ausente(s) na gôndola' ELSE 'Sem rupturas' END || CASE WHEN x.nota <> '' THEN ' · ' || left(x.nota, 160) ELSE '' END AS detalhe,
				CASE WHEN x.ausentes > 0 THEN 'aviso' ELSE 'ok' END AS tom, f.nome AS autor, NULL::numeric AS valor, '/vendas/crm-campo' AS link
			FROM crm_execucoes x JOIN crm_exec_campanhas cp ON cp.id = x.campanha_id JOIN funcionarios f ON f.id = x.vendedor_id
			WHERE x.pessoa_id = $1 AND x.status = 'concluida' AND x.concluida_em IS NOT NULL AND ` + prop,
		}
	case LTAgenda:
		if !c.agenda {
			return nil
		}
		lc := c.lojaCond(q, "i.loja_id", &lj)
		quem := "i.dono_id = " + q.Param(c.userID) + " OR (i.visibilidade = 'equipe' AND " + booleano(c.equipe) + ")"
		base := ` FROM agenda_itens i JOIN users u ON u.id = i.dono_id WHERE i.pessoa_id = $1 AND i.deleted_at IS NULL AND (i.loja_id IS NULL OR ` + lc + `) AND (` + quem + `)`
		return []string{
			`SELECT i.created_at AS quando, 'ag-novo:' || i.id AS chave, 'agendado' AS evento,
				CASE i.tipo WHEN 'retorno' THEN 'Retorno agendado' WHEN 'tarefa' THEN 'Tarefa criada' WHEN 'lembrete' THEN 'Lembrete criado' ELSE 'Compromisso agendado' END AS titulo,
				i.titulo || ' · ' || CASE WHEN i.dia_todo THEN to_char(i.inicio AT TIME ZONE 'America/Sao_Paulo', 'DD/MM/YYYY') ELSE to_char(i.inicio AT TIME ZONE 'America/Sao_Paulo', 'DD/MM/YYYY HH24:MI') END AS detalhe,
				'neutro' AS tom, u.nome AS autor, NULL::numeric AS valor, '/agenda' AS link` + base,
			`SELECT i.concluido_em, 'ag-ok:' || i.id, 'concluido',
				CASE i.tipo WHEN 'retorno' THEN 'Retorno concluído' WHEN 'tarefa' THEN 'Tarefa concluída' ELSE 'Concluído' END,
				i.titulo || CASE WHEN i.resultado <> '' THEN ' · ' || left(i.resultado, 160) ELSE '' END, 'ok', u.nome, NULL::numeric, '/agenda'` + base + ` AND i.concluido_em IS NOT NULL`,
		}
	case LTMensagens:
		var out []string
		if c.canais && len(c.telefones) > 0 {
			ph := q.Param(c.telefones)
			out = append(out, `SELECT coalesce(m.enviado_em, m.criado_em) AS quando, 'm-out:' || m.id AS chave, m.estado AS evento,
				CASE m.canal_tipo WHEN 'whatsapp' THEN 'WhatsApp' ELSE 'Telegram' END ||
					CASE m.estado WHEN 'enviada' THEN ' enviado' WHEN 'entregue' THEN ' entregue' WHEN 'lida' THEN ' lido' WHEN 'morta' THEN ': falha no envio' WHEN 'bloqueada' THEN ': bloqueado (sem consentimento)' ELSE ': na fila' END AS titulo,
				left(regexp_replace(m.texto, '\s+', ' ', 'g'), 140) AS detalhe, CASE WHEN m.estado IN ('morta', 'bloqueada') THEN 'aviso' ELSE 'neutro' END AS tom,
				m.criado_por_nome AS autor, NULL::numeric AS valor, '/configuracoes/canais-mensagem' AS link
				FROM msg_outbox m WHERE m.finalidade = 'cliente' AND NOT (`+booleano(c.semDivida)+` AND m.origem IN ('cobranca', 'boleto')) AND m.destino = ANY(`+ph+`::text[])`)
		}
		if c.orc || c.ven {
			esc := c.pedEscopo(q, &lj)
			out = append(out, `SELECT e.created_at, 'm-ped:' || e.id, `+mensageria.SituacaoNoHistorico+`,
				`+ltPedRotulo+` || CASE `+mensageria.SituacaoNoHistorico+` WHEN 'falhou' THEN ': falha no envio por ' WHEN 'retido' THEN ': envio retido no ' ELSE ' enviado por ' END || CASE e.canal WHEN 'email' THEN 'e-mail' WHEN 'whatsapp' THEN 'WhatsApp' ELSE 'SMS' END,
				coalesce(e.assunto, ''), CASE WHEN `+mensageria.SituacaoNoHistorico+` IN ('falhou', 'retido') THEN 'aviso' ELSE 'neutro' END, coalesce(e.ator_nome, ''), NULL::numeric, `+ltPedLink+`
				FROM pedido_envios e JOIN pedidos p ON p.id = e.pedido_id WHERE p.cliente_id = $1 AND `+esc)
		}
		if c.fiscal {
			out = append(out, `SELECT e.created_at, 'm-nota:' || e.id, e.status,
				`+ltNota+` || CASE e.status WHEN 'falhou' THEN ': falha no envio por e-mail' ELSE ' enviada por e-mail' END,
				coalesce(e.assunto, ''), CASE e.status WHEN 'falhou' THEN 'aviso' ELSE 'neutro' END, coalesce(e.ator_nome, ''), NULL::numeric, `+ltNotaLink+`
				FROM nota_envios e JOIN notas_fiscais n ON n.id = e.nota_id WHERE n.destinatario_id = $1 AND n.deleted_at IS NULL AND e.canal = 'email' AND `+c.lojaCond(q, "n.loja_id", &lj))
		}
		return out
	case LTNotas:
		out := []string{
			// anotações do próprio cadastro do cliente (quem abre a ficha já tem cadastros.clientes.ver)
			`SELECT n.created_at AS quando, 'n-pes:' || n.id AS chave, 'anotacao' AS evento, 'Anotação no cadastro' AS titulo, left(n.texto, 200) AS detalhe, 'neutro' AS tom,
				coalesce(n.ator_nome, '') AS autor, NULL::numeric AS valor, '' AS link
			FROM anotacoes n WHERE n.entidade = 'pessoa' AND n.entidade_id = $1`,
		}
		if c.orc || c.ven {
			esc := c.pedEscopo(q, &lj)
			out = append(out, `SELECT n.created_at, 'n-ped:' || n.id, 'anotacao', 'Anotação no ' || lower(`+ltPedRotulo+`), left(n.texto, 200), 'neutro', coalesce(n.ator_nome, ''), NULL::numeric, `+ltPedLink+`
				FROM anotacoes n JOIN pedidos p ON p.id = n.entidade_id WHERE n.entidade = 'pedido' AND p.cliente_id = $1 AND `+esc)
		}
		if c.receber {
			out = append(out, `SELECT n.created_at, 'n-lanc:' || n.id, 'anotacao', 'Anotação no título nº ' || l.numero, left(n.texto, 200), 'neutro', coalesce(n.ator_nome, ''), NULL::numeric, '/financeiro/contas-a-receber/' || l.id
				FROM anotacoes n JOIN lancamentos l ON l.id = n.entidade_id WHERE n.entidade = 'lancamento' AND l.pessoa_id = $1 AND l.tipo = 'receber' AND l.deleted_at IS NULL AND `+c.lojaCond(q, "l.loja_id", &lj))
		}
		return out
	}
	return nil
}

// ---------- cursor ----------

type cursorLT struct {
	quando time.Time
	chave  string
}

func codificarCursor(q time.Time, chave string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(q.UTC().Format(time.RFC3339Nano) + "|" + chave))
}

func decodificarCursor(s string) (*cursorLT, error) {
	if s == "" {
		return nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err == nil {
		if ts, chave, ok := strings.Cut(string(raw), "|"); ok && chave != "" {
			if t, e := time.Parse(time.RFC3339Nano, ts); e == nil {
				return &cursorLT{t, chave}, nil
			}
		}
	}
	return nil, apperr.Invalid(map[string]string{"cursor": "Cursor inválido. Recomece a lista."})
}

// ---------- service ----------

func (s *Service) contextoLinhaTempo(ctx context.Context, tx pgx.Tx, cliente uuid.UUID) (*ltCtx, []string, error) {
	c := &ltCtx{
		hoje: br.DataEm(s.agora()),
		orc:  temAlguma(ctx, "vendas.orcamentos.ver"),
		ven:  temAlguma(ctx, "vendas.vendas.ver"),
		// PRECO-76B: título, vencimento e recebimento são a situação financeira do cliente, da classe de crédito (PERM-17)
		receber: temAlguma(ctx, "financeiro.receber.ver") && !acesso.Restrito(ctx, acesso.ClasseCredito),
		fiscal:  temAlguma(ctx, "fiscal.notas.ver"),
		canais:  temAlguma(ctx, "config.canais|config.canais.ver"),
		// a mensagem de cobrança e a do boleto repetem número, valor e vencimento do título
		semDivida: acesso.Restrito(ctx, acesso.ClasseCredito),
		agenda:    temAlguma(ctx, "agenda.ver"),
		equipe:    temAlguma(ctx, "agenda.equipe.ver"),
		crm:       temAlguma(ctx, PermVisitar+"|"+PermVer+"|"+PermEditar),
		userID:    authctx.Atual(ctx).UserID,
	}
	lojas, restrito, err := perms.Restrito(ctx, tx)
	if err != nil {
		return nil, nil, err
	}
	c.lojas, c.restrito = lojas, restrito
	if c.crm && !gestorCRM(ctx, tx) {
		own, _, err := vendedorDoPrincipal(ctx, tx)
		if err != nil {
			if e, ok := apperr.As(err); !ok || e.Kind != apperr.KindForbidden {
				return nil, nil, err
			}
			c.crm = false // sem cadastro de funcionário não há «o que é meu»
		} else {
			c.proprio = &own
		}
	}
	var cel, tel string
	if err := tx.QueryRow(ctx, `SELECT coalesce(celular, ''), coalesce(telefone, '') FROM pessoas WHERE id = $1 AND papel = 'cliente' AND deleted_at IS NULL`, cliente).Scan(&cel, &tel); err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil, apperr.NotFound("Cliente")
		}
		return nil, nil, err
	}
	c.telefones = telefonesDe(cel, tel)
	if len(c.telefones) > 0 {
		// a fila de mensagens só guarda o número de destino: se outro cadastro da empresa usa o mesmo telefone, não dá para saber de quem
		// é a conversa, então a fonte é omitida (PENDENCIAS.md, CRM-G01)
		var outros int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM pessoas p WHERE p.id <> $1 AND p.deleted_at IS NULL AND
			regexp_replace(regexp_replace(coalesce(p.celular, ''), '\D', '', 'g'), '^55(\d{10,11})$', '\1') = ANY($2::text[])
			OR p.id <> $1 AND p.deleted_at IS NULL AND
			regexp_replace(regexp_replace(coalesce(p.telefone, ''), '\D', '', 'g'), '^55(\d{10,11})$', '\1') = ANY($2::text[])`, cliente, semDDI(c.telefones)).Scan(&outros); err != nil {
			return nil, nil, err
		}
		if outros > 0 {
			c.telefones = nil
		}
	}

	disp := []string{}
	for _, t := range rotulosLT {
		q := &ltq{Args: make([]any, 6)}
		if len(c.ramos(q, t.Chave)) > 0 {
			disp = append(disp, t.Chave)
		}
	}
	return c, disp, nil
}

// telefonesDe devolve as formas em que o número aparece como destino da fila de mensagens (só dígitos, com e sem 55).
func telefonesDe(nums ...string) []string {
	visto := map[string]bool{}
	out := []string{}
	add := func(d string) {
		if d != "" && !visto[d] {
			visto[d] = true
			out = append(out, d)
		}
	}
	for _, n := range nums {
		d := br.Digits(n)
		switch {
		case len(d) == 10 || len(d) == 11:
			add(d)
			add("55" + d)
		case (len(d) == 12 || len(d) == 13) && strings.HasPrefix(d, "55"):
			add(d)
			add(d[2:])
		}
	}
	return out
}

// semDDI devolve os números sem o 55 inicial (a forma que a consulta de duplicidade compara).
func semDDI(nums []string) []string {
	out := []string{}
	for _, n := range nums {
		if (len(n) == 12 || len(n) == 13) && strings.HasPrefix(n, "55") {
			n = n[2:]
		}
		out = append(out, n)
	}
	return out
}

func diaLT(s, campo string, fim bool) (*time.Time, error) {
	if s == "" {
		return nil, nil
	}
	d, okData := br.DataISOEm(s, br.Fuso)
	if !okData {
		return nil, apperr.Invalid(map[string]string{campo: br.MsgDataFormato})
	}
	if fim {
		d = d.AddDate(0, 0, 1)
	}
	return &d, nil
}

// LinhaDoTempo é a linha do tempo do cliente: os fatos de todos os módulos que a pessoa pode ver, do mais recente para o mais antigo.
func (s *Service) LinhaDoTempo(ctx context.Context, cliente uuid.UUID, f FiltroLinhaTempo) (PaginaLinhaTempo, error) {
	if err := perms.Require(ctx, "cadastros.clientes.ver"); err != nil {
		return PaginaLinhaTempo{}, err
	}
	limite := f.Limite
	if limite <= 0 {
		limite = ltPadrao
	}
	if limite > ltMaximo {
		limite = ltMaximo
	}
	cur, err := decodificarCursor(f.Cursor)
	if err != nil {
		return PaginaLinhaTempo{}, err
	}
	de, err := diaLT(f.De, "de", false)
	if err != nil {
		return PaginaLinhaTempo{}, err
	}
	ate, err := diaLT(f.Ate, "ate", true)
	if err != nil {
		return PaginaLinhaTempo{}, err
	}
	pedidos := map[string]bool{}
	for _, t := range strings.Split(f.Tipos, ",") {
		if t = strings.TrimSpace(t); t != "" {
			conhecido := false
			for _, r := range rotulosLT {
				conhecido = conhecido || r.Chave == t
			}
			if !conhecido {
				return PaginaLinhaTempo{}, apperr.Invalid(map[string]string{"tipos": "Tipo desconhecido: " + t + "."})
			}
			pedidos[t] = true
		}
	}

	out := PaginaLinhaTempo{Itens: []ItemLinhaTempo{}, TiposDisponiveis: []TipoLinhaTempo{}}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := acesso.ExigirRegistro(ctx, tx, acesso.DomClientes, acesso.OpVer, cliente, "Cliente"); err != nil { // PERM-05
			return err
		}
		c, disp, err := s.contextoLinhaTempo(ctx, tx, cliente)
		if err != nil {
			return err
		}
		liberado := map[string]bool{}
		for _, t := range disp {
			liberado[t] = true
		}
		for _, r := range rotulosLT {
			if liberado[r.Chave] {
				out.TiposDisponiveis = append(out.TiposDisponiveis, r)
			}
		}
		var todos []ItemLinhaTempo
		for _, r := range rotulosLT {
			if !liberado[r.Chave] || (len(pedidos) > 0 && !pedidos[r.Chave]) {
				continue
			}
			q := &ltq{}
			var cq, cc, cd, ca any = nil, nil, nil, nil
			if cur != nil {
				cq, cc = cur.quando, cur.chave
			}
			if de != nil {
				cd = *de
			}
			if ate != nil {
				ca = *ate
			}
			q.Args = []any{cliente, cq, cc, cd, ca, limite + 1}
			ramos := c.ramos(q, r.Chave)
			if len(ramos) == 0 {
				continue // o tipo está liberado, mas nenhum ramo se aplica a esta pessoa
			}
			// «$1::uuid IS NOT NULL» não filtra nada (o cliente nunca é nulo): é só a declaração do tipo de $1 (uuid) na consulta
			// externa, para que o parâmetro tenha tipo definido mesmo quando o tipo de linha escolhido usa $1 só dentro dos ramos.
			sql := `SELECT e.quando, e.chave, e.evento, e.titulo, e.detalhe, e.tom, e.autor, e.valor::text, e.link FROM (` + strings.Join(ramos, "\nUNION ALL\n") + `) e(` + ltCols + `)
				WHERE $1::uuid IS NOT NULL AND e.quando IS NOT NULL AND ($4::timestamptz IS NULL OR e.quando >= $4) AND ($5::timestamptz IS NULL OR e.quando < $5)
				  AND ($2::timestamptz IS NULL OR e.quando < $2 OR (e.quando = $2 AND e.chave COLLATE "C" < $3::text COLLATE "C"))
				ORDER BY e.quando DESC, e.chave COLLATE "C" DESC LIMIT $6`
			rows, err := tx.Query(ctx, sql, q.Args...)
			if err != nil {
				return err
			}
			for rows.Next() {
				it := ItemLinhaTempo{Tipo: r.Chave}
				if err := rows.Scan(&it.Quando, &it.ID, &it.Evento, &it.Titulo, &it.Detalhe, &it.Tom, &it.Autor, &it.Valor, &it.Link); err != nil {
					rows.Close()
					return err
				}
				todos = append(todos, it)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
		}
		sort.Slice(todos, func(i, j int) bool {
			if !todos[i].Quando.Equal(todos[j].Quando) {
				return todos[i].Quando.After(todos[j].Quando)
			}
			return todos[i].ID > todos[j].ID
		})
		if len(todos) > limite {
			todos = todos[:limite]
			ult := todos[limite-1]
			out.ProximoCursor = codificarCursor(ult.Quando, ult.ID)
		}
		out.Itens = append(out.Itens, todos...)
		return nil
	})
	return out, err
}
