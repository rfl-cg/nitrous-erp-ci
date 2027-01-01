package mensageria

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/whatsapp/graph"
)

// JanelaHoras é a janela de serviço da Meta: quanto tempo depois da última mensagem do cliente o texto livre vale.
const JanelaHoras = 24

// OficialInfo é o estado do WhatsApp oficial da empresa, para a tela da Central e para o agente. Nunca leva credencial.
type OficialInfo struct {
	Disponivel bool   `json:"disponivel" doc:"O servidor tem o WhatsApp oficial ativado (NITROUS_WHATSAPP_OFICIAL)"`
	Conectada  bool   `json:"conectada" doc:"A empresa conectou a conta da Meta na Central de integrações"`
	EmUso      bool   `json:"em_uso" doc:"O canal de WhatsApp da empresa está ativado e usa o provedor «WhatsApp oficial (Meta)»"`
	NumeroID   string `json:"numero_id" doc:"phone_number_id da conta conectada (vazio sem conexão)"`
	WebhookURL string `json:"webhook_url" doc:"Endereço a cadastrar no webhook do aplicativo na Meta (campo «Callback URL»); vazio sem conexão"`
	JanelaH    int    `json:"janela_horas" doc:"Horas, depois da última mensagem do cliente, em que o texto livre é permitido; fora delas, apenas modelo aprovado"`
}

// ModeloOficial é um modelo de mensagem da conta da empresa na Meta.
type ModeloOficial struct {
	Nome           string `json:"nome"`
	Idioma         string `json:"idioma" doc:"Código da Meta, ex.: pt_BR"`
	Situacao       string `json:"situacao" doc:"APPROVED, PENDING, REJECTED… (apenas APPROVED pode ser enviado)"`
	Aprovado       bool   `json:"aprovado"`
	Categoria      string `json:"categoria" doc:"Categoria de cobrança da Meta: utility, marketing ou authentication"`
	Corpo          string `json:"corpo" doc:"Texto do modelo, com {{1}}, {{2}}… no lugar das variáveis"`
	NumVariaveis   int    `json:"num_variaveis"`
	ExigeDocumento bool   `json:"exige_documento" doc:"O cabeçalho do modelo é um documento (PDF): é enviado pelo envio de pedidos e boletos"`
}

// permLeituraOficial: quem administra ou vê canais, ou envia mensagens/documentos pelo WhatsApp oficial (conversas, pedidos, orçamentos e
// boletos), precisa consultar se o transporte está ativo e quais modelos aprovados existem. Número e webhook continuam só para config.canais*.
const permLeituraOficial = Permissao + "|" + Permissao + ".ver|" + PermConversasResponder + "|vendas.vendas.editar|vendas.orcamentos.editar|financeiro.boletos.editar"

func (s *Service) oficialLigado() bool { return s.Credenciais != nil && s.URLWebhookOficial != "" }

// InfoOficial devolve o estado do WhatsApp oficial da empresa. Dados de configuração (numero_id e webhook_url) só saem para config.canais*.
func (s *Service) InfoOficial(ctx context.Context) (OficialInfo, error) {
	if err := perms.Require(ctx, permLeituraOficial); err != nil {
		return OficialInfo{}, err
	}
	out := OficialInfo{Disponivel: s.oficialLigado(), JanelaH: JanelaHoras}
	if !out.Disponivel {
		return out, nil
	}
	var remetente string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := canalDoTipo(ctx, tx, CanalWhatsApp)
		if c != nil {
			remetente = c.remetente
			out.EmUso = c.ativo && c.provedor == ProvedorMetaCloud
		}
		return err
	})
	if err != nil {
		return OficialInfo{}, err
	}
	cred, err := s.credenciaisDoCanal(ctx, remetente)
	switch {
	case errors.Is(err, ErroSemConexao):
	case err != nil:
		return OficialInfo{}, apperr.Conflict("Não foi possível abrir a conexão do WhatsApp oficial. Reconecte na Central de integrações.")
	default:
		out.Conectada = true
		if perms.Has(ctx, Permissao) || perms.Has(ctx, Permissao+".ver") {
			out.NumeroID = cred[credPhoneNumberID]
			out.WebhookURL = s.URLWebhookOficial + "?pid=" + out.NumeroID
		}
	}
	return out, nil
}

// modelosDaConta pergunta à Meta os modelos da conta conectada da empresa.
func (s *Service) modelosDaConta(ctx context.Context) ([]graph.ModeloMeta, error) {
	p, _ := s.provedor(ProvedorMetaCloud).(provedorModelos)
	if p == nil || !s.oficialLigado() {
		return nil, apperr.Conflict("O WhatsApp oficial não está ativado neste servidor.")
	}
	var remetente string
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := canalDoTipo(ctx, tx, CanalWhatsApp)
		if c != nil {
			remetente = c.remetente
		}
		return err
	}); err != nil {
		return nil, err
	}
	cred, err := s.credenciaisDoCanal(ctx, remetente)
	if errors.Is(err, ErroSemConexao) {
		return nil, apperr.Conflict("Conecte a conta do WhatsApp oficial na Central de integrações primeiro.")
	}
	if err != nil {
		return nil, apperr.Conflict("Não foi possível abrir a conexão do WhatsApp oficial. Reconecte na Central de integrações.")
	}
	lista, err := p.ModelosDe(ctx, Conta{Tipo: CanalWhatsApp, Credenciais: cred})
	if err != nil {
		var ep ErroProvedor
		if errors.As(err, &ep) {
			return nil, apperr.Conflict("A Meta recusou a consulta dos modelos: " + ep.Seguro + ".")
		}
		return nil, apperr.Conflict("A Meta não respondeu agora. Tente novamente em instantes.")
	}
	return lista, nil
}

// ModelosOficiais lista os modelos da conta da empresa na Meta, com o que falta saber para enviar (variáveis, categoria, situação).
func (s *Service) ModelosOficiais(ctx context.Context) ([]ModeloOficial, error) {
	if err := perms.Require(ctx, permLeituraOficial); err != nil {
		return nil, err
	}
	lista, err := s.modelosDaConta(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ModeloOficial, 0, len(lista))
	for _, m := range lista {
		out = append(out, ModeloOficial{Nome: m.Nome, Idioma: m.Idioma, Situacao: m.Situacao, Aprovado: m.Aprovado(), Categoria: m.CategoriaNossa(),
			Corpo: m.Corpo(), NumVariaveis: m.NumVariaveis(), ExigeDocumento: m.ExigeDocumento()})
	}
	return out, nil
}

// validarModeloOficial confere o modelo na conta da Meta (existe, aprovado, cabeçalho de documento ou não, variáveis válidas) e devolve
// o ModeloEnvio pronto, a categoria de cobrança e o texto preenchido para mostrar na conversa. Usado pelo envio da conversa (sem documento)
// e pelos fluxos de pedido e boleto (com documento PDF no cabeçalho).
func (s *Service) validarModeloOficial(ctx context.Context, nomeModelo, idioma string, variaveis []string, exigirDocumento bool) (*ModeloEnvio, string, string, error) {
	nomeModelo = strings.TrimSpace(nomeModelo)
	if nomeModelo == "" {
		return nil, "", "", apperr.InvalidMsg("Selecione um modelo aprovado.")
	}
	idioma = strings.TrimSpace(idioma)
	if idioma == "" {
		idioma = "pt_BR"
	}
	lista, err := s.modelosDaConta(ctx)
	if err != nil {
		return nil, "", "", err
	}
	var achado *graph.ModeloMeta
	for i := range lista {
		if lista[i].Nome == nomeModelo && lista[i].Idioma == idioma {
			achado = &lista[i]
		}
	}
	switch {
	case achado == nil:
		return nil, "", "", apperr.InvalidMsg("O modelo «" + nomeModelo + "» (" + idioma + ") não existe na conta da Meta.")
	case !achado.Aprovado():
		return nil, "", "", apperr.InvalidMsg("O modelo «" + nomeModelo + "» ainda não foi aprovado pela Meta (situação: " + achado.Situacao + ").")
	case !exigirDocumento && achado.ExigeDocumento():
		return nil, "", "", apperr.InvalidMsg("Este modelo contém um documento (PDF) no cabeçalho: é enviado junto com o pedido ou o boleto.")
	case exigirDocumento && !achado.ExigeDocumento():
		return nil, "", "", apperr.InvalidMsg("O modelo «" + nomeModelo + "» não tem documento (PDF) no cabeçalho. Selecione um modelo com cabeçalho de documento.")
	case len(variaveis) != achado.NumVariaveis():
		return nil, "", "", apperr.InvalidMsg(fmt.Sprintf("O modelo «%s» tem %d variável(is); você informou %d.", nomeModelo, achado.NumVariaveis(), len(variaveis)))
	}
	limpas := make([]string, len(variaveis))
	for i, v := range variaveis {
		if strings.TrimSpace(v) == "" || utf8.RuneCountInString(v) > 1024 || strings.ContainsAny(v, "\n\t") {
			return nil, "", "", apperr.InvalidMsg("Cada variável do modelo precisa de um texto de uma linha (até 1.024 caracteres).")
		}
		limpas[i] = strings.TrimSpace(v)
	}
	texto := achado.Renderizar(limpas)
	if strings.TrimSpace(texto) == "" {
		texto = "[modelo " + achado.Nome + "]"
	}
	return &ModeloEnvio{Nome: achado.Nome, Idioma: achado.Idioma, Variaveis: limpas}, achado.CategoriaNossa(), texto, nil
}

// PrepararModeloDocumento valida um modelo aprovado com cabeçalho de documento (PDF) para os fluxos de pedido e boleto.
// Confere também se o canal de WhatsApp está ligado no provedor oficial. Sem permissão própria: quem chama já autorizou o envio.
func (s *Service) PrepararModeloDocumento(ctx context.Context, nomeModelo, idioma string, variaveis []string) (*ModeloEnvio, string, string, error) {
	var oficial bool
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := canalDoTipo(ctx, tx, CanalWhatsApp)
		if c != nil {
			oficial = c.ativo && c.provedor == ProvedorMetaCloud
		}
		return err
	}); err != nil {
		return nil, "", "", err
	}
	if !oficial {
		return nil, "", "", apperr.Conflict("O WhatsApp oficial não está em uso: ative o canal de WhatsApp com o provedor «WhatsApp oficial (Meta)» em Canais de mensagem.")
	}
	return s.validarModeloOficial(ctx, nomeModelo, idioma, variaveis, true)
}

// EnvioOficial é o pedido de envio pelo WhatsApp oficial: texto livre (dentro da janela de 24 h) ou modelo aprovado com as variáveis.
type EnvioOficial struct {
	Contato   string   `json:"contato" minLength:"8" maxLength:"30" doc:"Telefone do cliente com DDD"`
	Texto     string   `json:"texto,omitempty" required:"false" maxLength:"1500" doc:"Texto livre: apenas se o cliente escreveu nas últimas 24 h"`
	Modelo    string   `json:"modelo,omitempty" required:"false" maxLength:"512" doc:"Nome do modelo aprovado (consulte os modelos da conta); pode ser usado dentro e fora da janela"`
	Idioma    string   `json:"idioma,omitempty" required:"false" maxLength:"16" doc:"Idioma do modelo (padrão pt_BR)"`
	Variaveis []string `json:"variaveis,omitempty" required:"false" maxItems:"20" doc:"Valores de {{1}}, {{2}}… na ordem"`
	Chave     string   `json:"chave,omitempty" required:"false" maxLength:"80" doc:"Opcional: repetir a chamada com a mesma chave não duplica a mensagem"`
}

// EnviarOficial enfileira uma mensagem pelo WhatsApp oficial, pela mesma fila de sempre (limites, tentativas, consentimento).
//   - Texto livre fora da janela de 24 h é RECUSADO com a explicação (só modelo aprovado vale);
//   - modelo é conferido na Meta (existe, aprovado, número de variáveis) e a categoria dele fica na mensagem, para o custo;
//   - dentro da janela o envio é uma resposta (sem exigir opt-in, mas nunca a quem pediu para sair); fora dela, um envio a cliente, que exige consentimento.
func (s *Service) EnviarOficial(ctx context.Context, in EnvioOficial) (MensagemFila, error) {
	if err := perms.Require(ctx, PermConversasResponder); err != nil {
		return MensagemFila{}, err
	}
	contato, err := NormalizarContato(CanalWhatsApp, in.Contato)
	if err != nil {
		return MensagemFila{}, apperr.InvalidMsg(err.Error())
	}
	texto, nomeModelo := strings.TrimSpace(in.Texto), strings.TrimSpace(in.Modelo)
	switch {
	case nomeModelo == "" && texto == "":
		return MensagemFila{}, apperr.InvalidMsg("Informe o texto ou selecione um modelo aprovado.")
	case nomeModelo != "" && texto != "":
		return MensagemFila{}, apperr.InvalidMsg("Envie o texto livre ou o modelo, nunca ambos.")
	case utf8.RuneCountInString(texto) > 1500:
		return MensagemFila{}, apperr.InvalidMsg("O texto excede 1.500 caracteres.")
	}
	var janela, oficial bool
	var canalID uuid.UUID
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := canalDoTipo(ctx, tx, CanalWhatsApp)
		if err != nil {
			return err
		}
		if c == nil || !c.ativo || c.provedor != ProvedorMetaCloud {
			return nil
		}
		oficial, canalID = true, c.id
		janela, err = janelaAberta(ctx, tx, c.id, contato)
		return err
	})
	if err != nil {
		return MensagemFila{}, err
	}
	if !oficial {
		return MensagemFila{}, apperr.Conflict("O WhatsApp oficial não está em uso: ative o canal de WhatsApp com o provedor «WhatsApp oficial (Meta)» em Canais de mensagem.")
	}
	chave := strings.TrimSpace(in.Chave)
	if chave == "" {
		chave = uuid.Must(uuid.NewV7()).String()
	}
	e := Entrada{Canal: CanalWhatsApp, Tipo: TipoTexto, Destino: contato, Origem: "oficial", Chave: "oficial:" + chave, Finalidade: FinalidadeCliente}
	if janela {
		e.Finalidade = FinalidadeResposta
	}
	if nomeModelo == "" {
		if !janela {
			return MensagemFila{}, apperr.Conflict(fmt.Sprintf("Fora da janela de %d h: o cliente não escreveu nas últimas %d horas e o WhatsApp permite apenas o envio de um modelo aprovado. Selecione um modelo.", JanelaHoras, JanelaHoras))
		}
		e.Texto = texto
	} else {
		mod, cat, txt, err := s.validarModeloOficial(ctx, nomeModelo, in.Idioma, in.Variaveis, false)
		if err != nil {
			return MensagemFila{}, err
		}
		e.Modelo, e.Categoria, e.Texto = mod, cat, txt
	}
	out, err := s.Enfileirar(ctx, e)
	if err == nil && out.Estado != EstadoBloqueada {
		// CH-IA: uma pessoa mandou mensagem nesta conversa, então a IA se cala por 12 h (como em Responder).
		_ = s.db.TxRegistrando(ctx, "mensageria: silenciar a IA depois do envio oficial humano", func(tx pgx.Tx) error {
			_, e := tx.Exec(ctx, `UPDATE msg_conversas SET ia_estado = 'humano', ia_motivo = '', ia_estado_em = now() WHERE canal_id = $1 AND contato = $2`, canalID, contato)
			return e
		})
	}
	return out, err
}

// Tarifas de referência da Meta para o Brasil, em microdólares (1 US$ = 1.000.000). Só servem à ESTIMATIVA da visão de Uso; a cobrança real
// vem na fatura da Meta, e a Meta pode mudar os valores. Regras: https://developers.facebook.com/docs/whatsapp/pricing. A tabela oficial de
// preços não foi lida: os três valores foram conferidos em 21/12/2026 em fontes de terceiros (blueticks.co e vectalk.com.br).
// A categoria «serviço» não tem tarifa aqui: desde 01/10/2026 cada número tem 1.000 mensagens de serviço grátis por mês e o excedente é
// cobrado, mas não há valor oficial confirmado, então ele NÃO entra na estimativa (a tela mostra o consumo da franquia).
const (
	tarifaMetaUtilidadeMicroUSD    int64 = 6_800
	tarifaMetaMarketingMicroUSD    int64 = 62_500
	tarifaMetaAutenticacaoMicroUSD int64 = 6_800
	tarifasMetaConferidasEm              = "2026-12-21"
	// FranquiaServicoMensal: mensagens de serviço grátis por número em cada mês civil, a partir de inicioFranquiaServico.
	FranquiaServicoMensal = 1000
	inicioFranquiaServico = "2026-10"
)

var tarifasMetaBrasilMicroUSD = map[string]int64{
	graph.CategoriaUtilidade:    tarifaMetaUtilidadeMicroUSD,
	graph.CategoriaMarketing:    tarifaMetaMarketingMicroUSD,
	graph.CategoriaAutenticacao: tarifaMetaAutenticacaoMicroUSD,
}

// UsoServicoMes é o consumo da franquia de mensagens de serviço num mês civil inteiro (mesmo que o período consultado pegue só parte dele).
type UsoServicoMes struct {
	Mes       string `json:"mes" doc:"AAAA-MM (horário de Brasília)"`
	Mensagens int    `json:"mensagens" doc:"Mensagens de serviço entregues no mês inteiro pelo número do canal (a franquia e a cobrança da Meta são sobre as entregues)"`
	Franquia  int    `json:"franquia" doc:"Grátis por número no mês; 0 antes de outubro de 2026, quando não havia franquia nem cobrança"`
	Excedente int    `json:"excedente" doc:"Acima da franquia: a Meta cobra, e NÃO está na estimativa"`
}

var ordemCategoriasMeta = []string{
	graph.CategoriaServico,
	graph.CategoriaUtilidade,
	graph.CategoriaMarketing,
	graph.CategoriaAutenticacao,
}

// UsoCategoriaWhatsApp resume o volume e a estimativa de gasto de uma categoria da Meta no período.
type UsoCategoriaWhatsApp struct {
	Categoria        string `json:"categoria" enum:"service,utility,marketing,authentication"`
	Mensagens        int    `json:"mensagens" doc:"Mensagens enviadas, entregues ou lidas nesta categoria no período"`
	Entregues        int    `json:"entregues" doc:"Mensagens confirmadas como entregues ou lidas pela Meta"`
	Lidas            int    `json:"lidas" doc:"Mensagens marcadas como lidas"`
	TarifaMicroUSD   int64  `json:"tarifa_microusd" doc:"Tarifa de referência da Meta no Brasil em microdólares (1 US$ = 1.000.000); 0 na categoria service, que não tem tarifa confirmada"`
	EstimadoMicroUSD int64  `json:"estimado_microusd" doc:"Gasto estimado na categoria em microdólares (mensagens entregues × tarifa de referência: a Meta cobra na entrega)"`
}

// UsoWhatsAppOficial é o resumo de uso e gasto estimado do WhatsApp oficial por categoria da Meta no período.
type UsoWhatsAppOficial struct {
	De                  string                 `json:"de" doc:"Primeiro dia do período (AAAA-MM-DD, horário de Brasília)"`
	Ate                 string                 `json:"ate" doc:"Último dia do período (AAAA-MM-DD, horário de Brasília)"`
	TotalMensagens      int                    `json:"total_mensagens" doc:"Soma das mensagens enviadas, entregues ou lidas no período"`
	Bloqueadas          int                    `json:"bloqueadas" doc:"Mensagens retidas (sem consentimento ou fora da janela) no período; não entram na estimativa"`
	Falhas              int                    `json:"falhas" doc:"Mensagens que falharam definitivamente (mortas) no período; não entram na estimativa"`
	EstimadoMicroUSD    int64                  `json:"estimado_microusd" doc:"Gasto estimado total no período em microdólares"`
	Categorias          []UsoCategoriaWhatsApp `json:"categorias" doc:"Sempre as quatro categorias da Meta (service, utility, marketing, authentication)"`
	ServicoPorMes       []UsoServicoMes        `json:"servico_por_mes" doc:"Franquia de mensagens de serviço de cada mês civil tocado pelo período"`
	TarifasConferidasEm string                 `json:"tarifas_conferidas_em" doc:"Data em que as tarifas de referência foram conferidas (AAAA-MM-DD)"`
}

const maxDiasUsoOficial = 366

// UsoOficial devolve o total de mensagens e o gasto estimado do WhatsApp oficial por categoria da Meta no período (fuso de Brasília).
// Sem datas, usa o mês atual (do dia 1 até hoje). A contagem de mensagens traz as enviadas (enviada/entregue/lida); o gasto estimado e a
// franquia de serviço contam só as entregues (entregue/lida), porque a Meta cobra na entrega. Bloqueadas e mortas vêm à parte. Requer config.canais ou config.canais.ver.
func (s *Service) UsoOficial(ctx context.Context, deStr, ateStr string) (UsoWhatsAppOficial, error) {
	if err := s.exigirVer(ctx); err != nil {
		return UsoWhatsAppOficial{}, err
	}
	agoraBR := s.agora().In(br.Fuso)
	atePadrao, _ := br.DataISOEm(br.DataEm(agoraBR), br.Fuso)
	dePadrao := br.InicioMes(atePadrao)

	de, ate := dePadrao, atePadrao
	campos := apperr.Fields{}
	if sDe := strings.TrimSpace(deStr); sDe != "" {
		if d, ok := br.DataISOEm(sDe, br.Fuso); ok {
			de = d
		} else {
			campos.Add("de", br.MsgDataInvalida)
		}
	}
	if sAte := strings.TrimSpace(ateStr); sAte != "" {
		if a, ok := br.DataISOEm(sAte, br.Fuso); ok {
			ate = a
		} else {
			campos.Add("ate", br.MsgDataInvalida)
		}
	}
	if len(campos) > 0 {
		return UsoWhatsAppOficial{}, apperr.Invalid(campos)
	}
	if de.After(ate) {
		return UsoWhatsAppOficial{}, apperr.Invalid(map[string]string{"de": "A data inicial não pode ser posterior à data final."})
	}
	if ate.Sub(de) > maxDiasUsoOficial*24*time.Hour {
		return UsoWhatsAppOficial{}, apperr.Invalid(map[string]string{"ate": fmt.Sprintf("O período máximo da consulta é de %d dias.", maxDiasUsoOficial)})
	}

	fim := ate.AddDate(0, 0, 1)
	type contagem struct{ env, ent, lid, bloq, fal int }
	porCat := map[string]contagem{}
	meses := []UsoServicoMes{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT categoria,
				count(*) FILTER (WHERE estado IN ('enviada', 'entregue', 'lida')),
				count(*) FILTER (WHERE estado IN ('entregue', 'lida')),
				count(*) FILTER (WHERE estado = 'lida'),
				count(*) FILTER (WHERE estado = 'bloqueada' AND expira_em IS NULL), -- aviso com hora marcada encerrado não é retenção
				count(*) FILTER (WHERE estado = 'morta')
			FROM msg_outbox
			WHERE categoria IS NOT NULL AND coalesce(enviado_em, criado_em) >= $1 AND coalesce(enviado_em, criado_em) < $2
			GROUP BY categoria`, de, fim)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var cat string
			var c contagem
			if err := rows.Scan(&cat, &c.env, &c.ent, &c.lid, &c.bloq, &c.fal); err != nil {
				return err
			}
			porCat[cat] = c
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for mes := br.InicioMes(de); !mes.After(ate); mes = br.FimMes(mes).AddDate(0, 0, 1) {
			m := UsoServicoMes{Mes: mes.Format("2006-01")}
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM msg_outbox WHERE categoria = $1 AND estado IN ('entregue', 'lida')
				AND coalesce(enviado_em, criado_em) >= $2 AND coalesce(enviado_em, criado_em) < $3`, graph.CategoriaServico, mes, br.FimMes(mes).AddDate(0, 0, 1)).Scan(&m.Mensagens); err != nil {
				return err
			}
			if m.Mes >= inicioFranquiaServico {
				m.Franquia = FranquiaServicoMensal
				m.Excedente = max(0, m.Mensagens-FranquiaServicoMensal)
			}
			meses = append(meses, m)
		}
		return nil
	})
	if err != nil {
		return UsoWhatsAppOficial{}, err
	}

	out := UsoWhatsAppOficial{
		De:                  br.DataEm(de),
		Ate:                 br.DataEm(ate),
		Categorias:          make([]UsoCategoriaWhatsApp, 0, len(ordemCategoriasMeta)),
		ServicoPorMes:       meses,
		TarifasConferidasEm: tarifasMetaConferidasEm,
	}
	for _, cat := range ordemCategoriasMeta {
		c := porCat[cat]
		tarifa := tarifasMetaBrasilMicroUSD[cat]
		est := int64(c.ent) * tarifa
		out.Categorias = append(out.Categorias, UsoCategoriaWhatsApp{
			Categoria:        cat,
			Mensagens:        c.env,
			Entregues:        c.ent,
			Lidas:            c.lid,
			TarifaMicroUSD:   tarifa,
			EstimadoMicroUSD: est,
		})
		out.TotalMensagens += c.env
		out.Bloqueadas += c.bloq
		out.Falhas += c.fal
		out.EstimadoMicroUSD += est
	}
	return out, nil
}
