package mensageria

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/whatsapp/graph"
)

// JanelaHoras é a janela de serviço da Meta: quanto tempo depois da última mensagem do cliente o texto livre vale.
const JanelaHoras = 24

// OficialInfo é o estado do WhatsApp oficial da empresa, para a tela da Central e para o agente. Nunca leva credencial.
type OficialInfo struct {
	Disponivel bool   `json:"disponivel" doc:"O servidor tem o WhatsApp oficial ligado (NITROUS_WHATSAPP_OFICIAL)"`
	Conectada  bool   `json:"conectada" doc:"A empresa conectou a conta da Meta na Central de integrações"`
	EmUso      bool   `json:"em_uso" doc:"O canal de WhatsApp da empresa está ligado e usa o provedor «WhatsApp oficial (Meta)»"`
	NumeroID   string `json:"numero_id" doc:"phone_number_id da conta conectada (vazio sem conexão)"`
	WebhookURL string `json:"webhook_url" doc:"Endereço a cadastrar no webhook do aplicativo na Meta (campo «Callback URL»); vazio sem conexão"`
	JanelaH    int    `json:"janela_horas" doc:"Horas, depois da última mensagem do cliente, em que o texto livre vale; fora delas só modelo aprovado"`
}

// ModeloOficial é um modelo de mensagem da conta da empresa na Meta.
type ModeloOficial struct {
	Nome           string `json:"nome"`
	Idioma         string `json:"idioma" doc:"Código da Meta, ex.: pt_BR"`
	Situacao       string `json:"situacao" doc:"APPROVED, PENDING, REJECTED… (só APPROVED pode ser enviado)"`
	Aprovado       bool   `json:"aprovado"`
	Categoria      string `json:"categoria" doc:"Categoria de cobrança da Meta: utility, marketing ou authentication"`
	Corpo          string `json:"corpo" doc:"Texto do modelo, com {{1}}, {{2}}… no lugar das variáveis"`
	NumVariaveis   int    `json:"num_variaveis"`
	ExigeDocumento bool   `json:"exige_documento" doc:"O cabeçalho do modelo é um documento (PDF): sai pelo envio de pedidos e boletos"`
}

func (s *Service) oficialLigado() bool { return s.Credenciais != nil && s.URLWebhookOficial != "" }

// InfoOficial devolve o estado do WhatsApp oficial da empresa (config.canais ou config.canais.ver).
func (s *Service) InfoOficial(ctx context.Context) (OficialInfo, error) {
	if err := s.exigirVer(ctx); err != nil {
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
		out.Conectada, out.NumeroID = true, cred[credPhoneNumberID]
		out.WebhookURL = s.URLWebhookOficial + "?pid=" + out.NumeroID
	}
	return out, nil
}

// modelosDaConta pergunta à Meta os modelos da conta conectada da empresa.
func (s *Service) modelosDaConta(ctx context.Context) ([]graph.ModeloMeta, error) {
	p, _ := s.provedor(ProvedorMetaCloud).(provedorModelos)
	if p == nil || !s.oficialLigado() {
		return nil, apperr.Conflict("O WhatsApp oficial não está ligado neste servidor.")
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
		return nil, apperr.Conflict("A Meta não respondeu agora. Tente de novo em instantes.")
	}
	return lista, nil
}

// ModelosOficiais lista os modelos da conta da empresa na Meta, com o que falta saber para enviar (variáveis, categoria, situação).
func (s *Service) ModelosOficiais(ctx context.Context) ([]ModeloOficial, error) {
	if err := s.exigirVer(ctx); err != nil {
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

// EnvioOficial é o pedido de envio pelo WhatsApp oficial: texto livre (dentro da janela de 24 h) ou modelo aprovado com as variáveis.
type EnvioOficial struct {
	Contato   string   `json:"contato" minLength:"8" maxLength:"30" doc:"Telefone do cliente com DDD"`
	Texto     string   `json:"texto,omitempty" required:"false" maxLength:"1500" doc:"Texto livre: só vale se o cliente escreveu nas últimas 24 h"`
	Modelo    string   `json:"modelo,omitempty" required:"false" maxLength:"512" doc:"Nome do modelo aprovado (veja os modelos da conta); vale dentro e fora da janela"`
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
		return MensagemFila{}, apperr.InvalidMsg("Escreva o texto ou escolha um modelo aprovado.")
	case nomeModelo != "" && texto != "":
		return MensagemFila{}, apperr.InvalidMsg("Envie o texto livre ou o modelo, não os dois.")
	case utf8.RuneCountInString(texto) > 1500:
		return MensagemFila{}, apperr.InvalidMsg("O texto passa de 1.500 caracteres.")
	}
	var janela, oficial bool
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := canalDoTipo(ctx, tx, CanalWhatsApp)
		if err != nil {
			return err
		}
		if c == nil || !c.ativo || c.provedor != ProvedorMetaCloud {
			return nil
		}
		oficial = true
		janela, err = janelaAberta(ctx, tx, c.id, contato)
		return err
	})
	if err != nil {
		return MensagemFila{}, err
	}
	if !oficial {
		return MensagemFila{}, apperr.Conflict("O WhatsApp oficial não está em uso: ligue o canal de WhatsApp com o provedor «WhatsApp oficial (Meta)» em Canais de mensagem.")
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
			return MensagemFila{}, apperr.Conflict(fmt.Sprintf("Fora da janela de %d h: o cliente não escreveu nas últimas %d horas e o WhatsApp só deixa enviar um modelo aprovado. Escolha um modelo.", JanelaHoras, JanelaHoras))
		}
		e.Texto = texto
		return s.Enfileirar(ctx, e)
	}
	idioma := strings.TrimSpace(in.Idioma)
	if idioma == "" {
		idioma = "pt_BR"
	}
	lista, err := s.modelosDaConta(ctx)
	if err != nil {
		return MensagemFila{}, err
	}
	var achado *graph.ModeloMeta
	for i := range lista {
		if lista[i].Nome == nomeModelo && lista[i].Idioma == idioma {
			achado = &lista[i]
		}
	}
	switch {
	case achado == nil:
		return MensagemFila{}, apperr.InvalidMsg("O modelo «" + nomeModelo + "» (" + idioma + ") não existe na conta da Meta.")
	case !achado.Aprovado():
		return MensagemFila{}, apperr.InvalidMsg("O modelo «" + nomeModelo + "» ainda não foi aprovado pela Meta (situação: " + achado.Situacao + ").")
	case achado.ExigeDocumento():
		return MensagemFila{}, apperr.InvalidMsg("Este modelo leva um documento (PDF) no cabeçalho: ele sai pelo envio do pedido ou do boleto.")
	case len(in.Variaveis) != achado.NumVariaveis():
		return MensagemFila{}, apperr.InvalidMsg(fmt.Sprintf("O modelo «%s» tem %d variável(is); você informou %d.", nomeModelo, achado.NumVariaveis(), len(in.Variaveis)))
	}
	for _, v := range in.Variaveis {
		if strings.TrimSpace(v) == "" || utf8.RuneCountInString(v) > 1024 || strings.ContainsAny(v, "\n\t") {
			return MensagemFila{}, apperr.InvalidMsg("Cada variável do modelo precisa de um texto de uma linha (até 1.024 caracteres).")
		}
	}
	e.Modelo = &ModeloEnvio{Nome: achado.Nome, Idioma: achado.Idioma, Variaveis: in.Variaveis}
	e.Categoria = achado.CategoriaNossa()
	e.Texto = achado.Renderizar(in.Variaveis)
	if strings.TrimSpace(e.Texto) == "" {
		e.Texto = "[modelo " + achado.Nome + "]"
	}
	return s.Enfileirar(ctx, e)
}
