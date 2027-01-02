package conversa

// CRM-G07: «Ler pedido». Uma foto, um PDF, uma planilha (XLSX/CSV) ou um áudio viram um RASCUNHO de linhas para a pessoa conferir. Ler
// não grava nada (nem guarda o arquivo: ele vive só na memória da requisição); gravar é o passo «aplicar», por toque da pessoa, que passa
// pelo MESMO caminho do pedido vivo (Service.aplicar → vendas.Criar/Atualizar): tabela de preço, alçada, loja, permissões e estoque
// valem como num pedido digitado. O gasto de IA entra no teto diário (iagasto): origem «ler_pedido» para foto e PDF, «voz» para o áudio.

import (
	"bytes"
	"context"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/arquivo"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/vendas"
)

const (
	maxArquivoPedido   = arquivo.MaxPedido // foto, PDF e planilha; o áudio tem o teto próprio da transcrição
	prazoLeituraPedido = 60 * time.Second
	maxOpcoesLeitura   = 6
)

// PropostaLinha é uma linha do rascunho. Situacao: «casou» (um produto só, item_id preenchido), «escolher» (mais de um candidato: a pessoa
// escolhe em «opcoes») ou «sem_produto» (nada no catálogo: a pessoa busca ou descarta).
type PropostaLinha struct {
	Indice     int           `json:"indice"`
	Texto      string        `json:"texto" doc:"Como a linha veio escrita no arquivo"`
	Descricao  string        `json:"descricao"`
	Codigo     string        `json:"codigo"`
	Quantidade string        `json:"quantidade" doc:"Ponto decimal; sem número no arquivo, 1 (com aviso)"`
	Unidade    string        `json:"unidade" doc:"A palavra da embalagem que o arquivo disse (cx, caixa, kg…); o servidor a casa com as embalagens do produto ao gravar"`
	Situacao   string        `json:"situacao" enum:"casou,escolher,sem_produto"`
	ItemID     *uuid.UUID    `json:"item_id"`
	Nome       string        `json:"nome"`
	Preco      string        `json:"preco" doc:"Preço de tabela, só para conferir; prevalece o preço calculado pelo serviço de vendas ao salvar"`
	Estoque    string        `json:"estoque"`
	Opcoes     []CartaoOpcao `json:"opcoes"`
	Aviso      string        `json:"aviso"`
}

// LeituraPedido é o rascunho. Nada foi gravado. Motivo vem preenchido quando a IA não pôde ler: ia_desligada, teto_ia, teto_ia_plataforma, sem_ia, indisponivel.
type LeituraPedido struct {
	Tipo        string          `json:"tipo" enum:"foto,pdf,planilha,audio"`
	Linhas      []PropostaLinha `json:"linhas"`
	Ignoradas   int             `json:"ignoradas" doc:"Linhas do arquivo não convertidas em item (sem produto, ou além do limite)"`
	Transcricao string          `json:"transcricao" doc:"Áudio: o texto ouvido, para a pessoa conferir"`
	Motivo      string          `json:"motivo" doc:"Quando a IA não leu: ia_desligada, teto_ia, teto_ia_plataforma, sem_ia ou indisponivel"`
	Aviso       string          `json:"aviso,omitempty" doc:"Texto da recusa da IA, quando a empresa ou o sistema a impedem"`
	Avisos      []string        `json:"avisos"`
}

// tipoDoArquivo reconhece o formato pelos primeiros bytes (o Content-Type e o nome do cliente não valem).
func tipoDoArquivo(b []byte) (tipo, mediaType string) {
	switch img := arquivo.Imagem(b); {
	case img != "" && img != "image/gif": // o leitor de foto não recebe GIF
		return "foto", img
	case arquivo.PDF(b):
		return "pdf", "application/pdf"
	case arquivo.Audio(b) != "":
		return "audio", arquivo.Audio(b)
	case bytes.HasPrefix(b, []byte("PK\x03\x04")):
		return "planilha", ".xlsx"
	case len(b) > 0 && pareceTexto(b):
		return "planilha", ".csv"
	}
	return "", ""
}

// pareceTexto diz se o começo do arquivo parece texto (CSV, em UTF-8 ou Windows-1252): sem byte zero. O leitor de CSV recusa o resto.
func pareceTexto(b []byte) bool {
	if len(b) > 4096 {
		b = b[:4096]
	}
	return !bytes.Contains(b, []byte{0})
}

// LerArquivoPedido monta o rascunho a partir do arquivo. Erros de entrada (permissão, formato, tamanho) são erros; a IA indisponível
// não: a resposta vem sem linhas, com o «motivo». duracaoMs só vale para áudio.
func (s *Service) LerArquivoPedido(ctx context.Context, arquivo []byte, duracaoMs int) (LeituraPedido, error) {
	if err := perms.Require(ctx, permCriar); err != nil {
		return LeituraPedido{}, err
	}
	pr, err := s.principal(ctx)
	if err != nil {
		return LeituraPedido{}, err
	}
	if len(arquivo) == 0 {
		return LeituraPedido{}, apperr.Invalid(map[string]string{"arquivo": "Selecione o arquivo do pedido."})
	}
	tipo, media := tipoDoArquivo(arquivo)
	if tipo == "" {
		return LeituraPedido{}, apperr.Invalid(map[string]string{"arquivo": "Formato não aceito. Envie foto (JPEG, PNG, WebP), PDF, planilha (XLSX ou CSV) ou áudio."})
	}
	if tipo == "audio" && len(arquivo) > maxAudioBytes || tipo != "audio" && len(arquivo) > maxArquivoPedido {
		return LeituraPedido{}, apperr.Invalid(map[string]string{"arquivo": "O arquivo é grande demais."})
	}
	if tipo != "planilha" {
		if err := perms.Require(ctx, "ia.usar"); err != nil {
			return LeituraPedido{}, err
		}
		canal := acesso.CanalIADe(ctx)
		if tipo == "audio" {
			canal = acesso.CanalIAVoz
		}
		if err := acesso.ExigirCanalIA(ctx, canal); err != nil {
			return LeituraPedido{}, err
		}
		// foto e PDF também passam pelo razão (origem ler_pedido); o áudio vai pela transcrição, sem módulo na origem: a guarda é daqui
		if err := acesso.ExigirModuloIA(ctx, acesso.IAVendas); err != nil {
			return LeituraPedido{}, err
		}
	}
	// o limite vem antes de qualquer leitura: cada foto ou áudio custa CPU e dinheiro de IA
	if retry, ok := s.limiteLeitura.Permitir(pr.UserID.String()); !ok {
		return LeituraPedido{}, apperr.TooManyRequests("Muitas leituras de pedido em sequência. Aguarde um instante ou digite o pedido.", retry)
	}
	out := LeituraPedido{Tipo: tipo, Linhas: []PropostaLinha{}, Avisos: []string{}}
	var lidas []LinhaDoArquivo
	switch tipo {
	case "planilha":
		if lidas, err = linhasDePlanilha("pedido"+media, arquivo); err != nil {
			return LeituraPedido{}, err
		}
	case "audio":
		tr, err := s.Transcrever(ctx, arquivo, "", duracaoMs)
		if err != nil {
			return LeituraPedido{}, err
		}
		out.Transcricao = tr.Texto
		var ign int
		lidas, ign = linhasDeTexto(tr.Texto)
		out.Ignoradas += ign
	default: // foto e PDF
		if s.leitor == nil {
			out.Motivo = "sem_ia"
			return out, nil
		}
		lc, cancel := context.WithTimeout(context.WithoutCancel(ctx), prazoLeituraPedido)
		defer cancel()
		lidas, err = s.leitor.Ler(lc, ai.Anexo{MediaType: media, Data: arquivo})
		if err != nil {
			if motivo, aviso, ok := semIA(err); ok {
				out.Motivo, out.Aviso = motivo, aviso
				return out, nil
			}
			if ae, ok := apperr.As(err); ok && ae.Kind == apperr.KindInvalid {
				return LeituraPedido{}, err
			}
			slog.WarnContext(ctx, "ler pedido: falha na leitura por IA", "err", err)
			out.Motivo = "indisponivel"
			return out, nil
		}
	}
	linhas, ign := validarLinhas(lidas)
	out.Ignoradas += ign
	out.Linhas = s.propor(ctx, &vivo{LojaID: pr.LojaID}, linhas)
	if len(out.Linhas) == 0 {
		out.Avisos = append(out.Avisos, "Nenhuma linha de produto encontrada no arquivo.")
	}
	casadas := 0
	for _, l := range out.Linhas {
		if l.Situacao == "casou" {
			casadas++
		}
	}
	// só contagens: nunca o conteúdo do arquivo
	_ = s.db.TxRegistrando(ctx, "conversa.auditar_pedido_lido", func(tx pgx.Tx) error {
		return audit.Log(ctx, tx, "ia", pr.UserID, "pedido_lido_de_arquivo", map[string]any{"tipo": tipo, "linhas": len(out.Linhas), "casadas": casadas, "ignoradas": out.Ignoradas, "bytes": len(arquivo)})
	})
	return out, nil
}

// propor casa cada linha com o catálogo pela mesma busca da conversa (código, código de barras, nome; BUSCA-01) e pela mesma regra de
// «um só» (unico). Não grava nada.
func (s *Service) propor(ctx context.Context, v *vivo, linhas []PropostaLinha) []PropostaLinha {
	for i := range linhas {
		l := &linhas[i]
		l.Opcoes = []CartaoOpcao{}
		l.Situacao = "sem_produto"
		termos := []string{l.Codigo, l.Descricao}
		if l.Codigo == "" {
			termos = termos[1:]
		}
		for _, termo := range termos {
			if termo == "" {
				continue
			}
			lista, err := s.buscarItens(ctx, v, termo, maxOpcoesLeitura)
			if err != nil {
				l.Aviso = juntarAviso(l.Aviso, "Não foi possível buscar este produto agora.")
				break
			}
			if len(lista) == 0 {
				continue
			}
			if it := unico(lista, termo); it != nil {
				if it.PossuiVariacoes {
					if ops, err := s.opcoesVariacao(ctx, itemBasico{ID: it.ID, Nome: it.Nome}); err == nil && len(ops) > 0 {
						l.Situacao, l.Opcoes = "escolher", ops
						l.Aviso = juntarAviso(l.Aviso, it.Nome+" tem variações: escolha uma.")
						break
					}
				}
				id := it.ID
				l.Situacao, l.ItemID, l.Nome, l.Preco, l.Estoque = "casou", &id, it.Nome, brl(it.ValorVenda), it.Estoque+" "+it.UnidadeSigla
				break
			}
			l.Situacao, l.Opcoes = "escolher", opcoesDe(lista)
			break
		}
	}
	return linhas
}

func juntarAviso(a, b string) string {
	if a == "" {
		return b
	}
	return a + " " + b
}

// ---------- aplicar ----------

type AplicarLinha struct {
	ItemID     uuid.UUID `json:"item_id"`
	Quantidade string    `json:"quantidade" maxLength:"20"`
	Unidade    string    `json:"unidade,omitempty" required:"false" maxLength:"20" doc:"A palavra da embalagem do arquivo; o servidor a casa com as embalagens do produto"`
}

type AplicarLeituraInput struct {
	Linhas []AplicarLinha `json:"linhas" minItems:"1" maxItems:"80" doc:"As linhas que a pessoa conferiu e quer no pedido (ids que o servidor confere novamente)"`
	// ConversaID e MensagemID (L6): o arquivo veio da caixa de conversas. O cliente do pedido é o da conversa, decidido pelo servidor.
	ConversaID *uuid.UUID `json:"conversa_id,omitempty" required:"false" doc:"Conversa de onde o arquivo veio (com mensagem_id). O cliente é o da conversa; sem cliente, é aceito apenas em pedido vazio"`
	MensagemID *uuid.UUID `json:"mensagem_id,omitempty" required:"false" doc:"Mensagem com o arquivo (com conversa_id)"`
}

// AplicarLeitura coloca no pedido vivo as linhas que a pessoa conferiu, numa só gravação (um «desfazer» tira todas). É o toque de
// confirmação: passa por Service.aplicar, então preço, alçada e estoque seguem as regras de sempre; o que o arquivo escreveu não entra
// aqui, só os ids e as quantidades que a pessoa aceitou, conferidos de novo no banco da empresa.
func (s *Service) AplicarLeitura(ctx context.Context, in AplicarLeituraInput) (ComandoOutput, error) {
	if err := perms.Require(ctx, permCriar); err != nil {
		return ComandoOutput{}, err
	}
	pr, err := s.principal(ctx)
	if err != nil {
		return ComandoOutput{}, err
	}
	if len(in.Linhas) == 0 || len(in.Linhas) > maxLinhasLeitura {
		return ComandoOutput{}, apperr.Invalid(map[string]string{"linhas": "Escolha de 1 a 80 linhas."})
	}
	pr.Canal = "ia"
	ctx = authctx.With(ctx, pr)

	type pronta struct {
		b   itemBasico
		qtd string
		emb *CartaoEmbalagem
	}
	prontas := make([]pronta, 0, len(in.Linhas))
	for _, l := range in.Linhas {
		d, ok := num.TextoMisto(l.Quantidade)
		if !ok || !d.IsPositive() || d.GreaterThan(maxQuantidadeDecimal) {
			return ComandoOutput{}, apperr.Invalid(map[string]string{"linhas": "A quantidade precisa ser maior que zero."})
		}
		b, err := s.itemBasico(ctx, l.ItemID) // sob a empresa da sessão: id de outra empresa é «não encontrado»
		if err != nil {
			return ComandoOutput{}, err
		}
		if b.PossuiVariacoes {
			return ComandoOutput{}, apperr.Conflict(b.Nome + " tem variações: escolha uma delas.")
		}
		p := pronta{b: b, qtd: d.Round(3).String()}
		if un := unidadeLida(l.Unidade); un != "" && un != "un" {
			p.emb = embalagemPorFala(s.embalagensDe(ctx, []uuid.UUID{b.ID})[b.ID], un)
		}
		prontas = append(prontas, p)
	}

	// conferido antes de abrir o pedido vivo: um arquivo ou cliente que não vale não deixa nada para trás
	daConversa := in.ConversaID != nil || in.MensagemID != nil
	cliente, err := s.clienteDoArquivo(ctx, in.ConversaID, in.MensagemID)
	if err != nil {
		return ComandoOutput{}, err
	}

	v, err := s.carregar(ctx, pr, true)
	if err != nil {
		return ComandoOutput{}, err
	}
	defer s.travar(v.ID)()
	if v2, err := s.carregar(ctx, pr, true); err == nil && v2 != nil {
		v = v2
	}
	if v.Estado != "aberto" {
		return ComandoOutput{}, apperr.Conflict("Este pedido já foi encerrado.")
	}
	if daConversa {
		if _, err := s.obterPedido(ctx, v); err != nil { // traz o cliente que o orçamento tem agora
			return ComandoOutput{}, err
		}
		if err := pedidoRecebeArquivo(v, cliente); err != nil {
			return ComandoOutput{}, err
		}
	}
	r := &resultado{}
	e := &execucao{s: s, v: v, r: r}
	criado, err := s.aplicar(ctx, v, "", func(pin *vendas.PedidoInput) error {
		// de novo sobre o que vai ser gravado (pin traz o cliente do orçamento lido agora): o arquivo nunca troca o cliente dele
		if daConversa && pin.ClienteID != nil && (cliente == nil || *pin.ClienteID != *cliente) {
			return erroOutroCliente(cliente)
		}
		if cliente != nil {
			pin.ClienteID = cliente
		}
		for _, p := range prontas {
			var embID *uuid.UUID
			if p.emb != nil {
				embID = &p.emb.ID
			}
			somou := false
			for i := range pin.Itens {
				l := &pin.Itens[i]
				if l.ItemID == p.b.ID && num.IgualPtr(l.EmbalagemID, embID) && caixaDeHoje(*l, p.emb) {
					l.Quantidade = num.DecOuZero(l.Quantidade).Add(num.DecOuZero(p.qtd)).String()
					somou = true
					break
				}
			}
			if !somou {
				pin.Itens = append(pin.Itens, vendas.PedidoItemInput{ItemID: p.b.ID, Quantidade: p.qtd, EmbalagemID: embID})
			}
		}
		return nil
	})
	if err != nil {
		return ComandoOutput{}, err
	}
	msg := "Coloquei " + plural(len(prontas), "linha", "linhas") + " do arquivo no pedido."
	if criado == nil && v.PedidoID == nil {
		msg = "Anotei " + plural(len(prontas), "linha", "linhas") + " do arquivo. Diga o cliente (ex.: «cliente Maria») para criar o orçamento."
	}
	avisos := 0
	for _, p := range prontas {
		if a := s.avisoEstoque(ctx, v, p.b.ID, p.qtd, p.emb); a != "" && avisos < 3 {
			msg += " " + p.b.Nome + ":" + strings.TrimPrefix(a, " ")
			avisos++
		}
	}
	r.dizer(msg)
	v.Pendente = nil
	if err := e.mostrarCarrinho(ctx); err != nil {
		return ComandoOutput{}, err
	}
	r.entendido = true
	_ = s.db.TxRegistrando(ctx, "conversa.auditar_pedido_aplicado", func(tx pgx.Tx) error {
		return audit.Log(ctx, tx, "ia", pr.UserID, "pedido_lido_aplicado", map[string]any{"linhas": len(prontas), "pedido_id": v.PedidoID})
	})
	return s.fechar(ctx, v, r, false, "", e)
}

func plural(n int, um, varios string) string {
	if n == 1 {
		return "1 " + um
	}
	return strconv.Itoa(n) + " " + varios
}

// clienteDoArquivo diz de qual cliente é o arquivo da conversa (conversas.ver); nil = o arquivo não veio de uma conversa, ou não há um
// cliente único para o número. Quem chama nunca informa o cliente.
func (s *Service) clienteDoArquivo(ctx context.Context, conversa, mensagem *uuid.UUID) (*uuid.UUID, error) {
	if conversa == nil && mensagem == nil {
		return nil, nil
	}
	if conversa == nil || mensagem == nil || s.ClienteDoArquivo == nil {
		return nil, apperr.Invalid(map[string]string{"mensagem_id": "Informe a conversa e a mensagem do arquivo."})
	}
	id, err := s.ClienteDoArquivo(ctx, *conversa, *mensagem)
	if err != nil || id == nil {
		return nil, err
	}
	if _, err := s.nomeClienteValido(ctx, *id); err != nil {
		if a, ok := apperr.As(err); ok && a.Kind == apperr.KindNotFound {
			return nil, apperr.Conflict("O cliente desta conversa está inativo ou foi excluído. Reative o cadastro dele, ou lance este pedido em um novo orçamento.")
		}
		return nil, err
	}
	return id, nil
}

// pedidoRecebeArquivo: o arquivo de um cliente nunca entra no pedido de outro nem leva junto o que estava anotado sem cliente; o de um
// número sem cliente só entra num pedido vazio.
func pedidoRecebeArquivo(v *vivo, cliente *uuid.UUID) error {
	temLinha := len(v.Soltos) > 0 || v.PedidoID != nil
	if (cliente == nil && (v.ClienteID != nil || temLinha)) ||
		(cliente != nil && v.ClienteID != nil && *v.ClienteID != *cliente) || (cliente != nil && v.ClienteID == nil && temLinha) {
		return erroOutroCliente(cliente)
	}
	return nil
}

func erroOutroCliente(cliente *uuid.UUID) error {
	if cliente == nil {
		return apperr.Conflict("Este arquivo não tem um cliente definido pelo número e já há um pedido em andamento no Assistente. Conclua ou cancele aquele pedido antes, ou lance este em um novo orçamento.")
	}
	return apperr.Conflict("Há um pedido em andamento no Assistente para outro cliente. Conclua ou cancele aquele pedido antes, ou lance este em um novo orçamento.")
}
