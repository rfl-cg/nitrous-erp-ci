package vendas

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/numeracao"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/importacao"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/planilha"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
)

// Importação de orçamentos e vendas por planilha (V-02b). Usa o mesmo assistente das importações de Cadastros e Itens (tabela
// `importacoes`, `cadastros.LerPlanilha`, `cadastros.Importacao`, passos envio → mapeamento → conferência → importação) e o mesmo
// caminho de criação dos documentos (`gravar`), com o sinal `importado`: o documento é histórico, então a situação só o rotula e
// nada baixa estoque nem lança financeiro (veja gravar). O último mapeamento de colunas fica por empresa (`importacao_mapeamentos`).
//
// A planilha tem uma linha por item. As linhas com o mesmo «Número» são o mesmo documento; sem número, cada linha é um documento.
// Cada documento entra ou fica de fora por inteiro (savepoint); os que falham voltam como erro por linha e os outros entram.

type camposPedido struct {
	cadastros.CampoImport
	sinonimos []string
}

var camposImportPedido = []camposPedido{
	{cadastros.CampoImport{Chave: "numero", Nome: "Número do documento"}, []string{"numero", "n", "nº", "n°", "no", "codigo do pedido", "numero do pedido", "pedido", "documento"}},
	{cadastros.CampoImport{Chave: "data", Nome: "Data"}, []string{"data", "data da venda", "data do orcamento", "data do pedido", "emissao", "data de emissao"}},
	{cadastros.CampoImport{Chave: "cliente_documento", Nome: "CPF/CNPJ do cliente"}, []string{"cpf", "cnpj", "cpf/cnpj", "cnpj/cpf", "cpf cnpj", "documento do cliente", "cpf/cnpj do cliente"}},
	{cadastros.CampoImport{Chave: "cliente_codigo", Nome: "Código do cliente"}, []string{"codigo do cliente", "cod cliente", "cod. cliente", "id do cliente"}},
	{cadastros.CampoImport{Chave: "cliente_nome", Nome: "Nome do cliente"}, []string{"cliente", "nome do cliente", "nome cliente", "razao social"}},
	{cadastros.CampoImport{Chave: "item_codigo", Nome: "Código do produto ou serviço"}, []string{"codigo", "codigo do produto", "cod produto", "cod. produto", "sku", "codigo do item", "referencia"}},
	{cadastros.CampoImport{Chave: "item_barras", Nome: "Código de barras"}, []string{"codigo de barras", "ean", "gtin", "barras"}},
	{cadastros.CampoImport{Chave: "item_nome", Nome: "Nome do produto ou serviço"}, []string{"produto", "item", "nome do produto", "descricao", "servico", "produto/servico", "produto ou servico"}},
	{cadastros.CampoImport{Chave: "quantidade", Nome: "Quantidade"}, []string{"quantidade", "qtd", "qtde", "qde"}},
	{cadastros.CampoImport{Chave: "valor_unit", Nome: "Valor unitário"}, []string{"valor unitario", "valor unit", "preco", "preco unitario", "vl unitario", "valor"}},
	{cadastros.CampoImport{Chave: "desconto", Nome: "Desconto do item (R$)"}, []string{"desconto", "desconto do item", "desc"}},
	{cadastros.CampoImport{Chave: "frete", Nome: "Frete do documento (R$)"}, []string{"frete", "valor do frete"}},
	{cadastros.CampoImport{Chave: "situacao", Nome: "Situação"}, []string{"situacao", "status"}},
	{cadastros.CampoImport{Chave: "observacoes", Nome: "Observações"}, []string{"observacoes", "observacao", "obs"}},
}

// CamposLinhaPedido são os campos de produto e quantidade da importação de pedidos, com os mesmos sinônimos de cabeçalho. A leitura de
// pedido por planilha (CRM-G07) usa este vocabulário em vez de ter o seu: uma planilha que a importação entende, a conversa também entende.
func CamposLinhaPedido() []cadastros.CampoComSinonimos {
	var out []cadastros.CampoComSinonimos
	for _, c := range camposImportPedido {
		switch c.Chave {
		case "item_codigo", "item_barras", "item_nome", "quantidade":
			out = append(out, cadastros.CampoComSinonimos{Chave: c.Chave, Sinonimos: c.sinonimos})
		}
	}
	return out
}

func camposPedidoLista() []cadastros.CampoImport {
	out := make([]cadastros.CampoImport, len(camposImportPedido))
	for i, c := range camposImportPedido {
		out[i] = c.CampoImport
	}
	return out
}

func campoPedidoValido(chave string) bool {
	for _, c := range camposImportPedido {
		if c.Chave == chave {
			return true
		}
	}
	return false
}

func entidadeImportacao(etapa string) string { return "pedido_" + etapa }

func etapaDaImportacao(entidade string) (string, bool) {
	for _, e := range []string{Orcamento, Venda} {
		if entidade == entidadeImportacao(e) {
			return e, true
		}
	}
	return "", false
}

func permImportar(etapa string) string { return perm(etapa, "importar") }

// PreviaImportacaoPedidos é a conferência (passo 3): uma linha por linha da planilha, com o erro do documento a que ela pertence.
type PreviaImportacaoPedidos struct {
	Total           int                     `json:"total" doc:"Linhas da planilha"`
	Validas         int                     `json:"validas"`
	Invalidas       int                     `json:"invalidas"`
	Documentos      int                     `json:"documentos" doc:"Documentos que entram"`
	TotalDocumentos int                     `json:"total_documentos" doc:"Documentos da planilha (linhas com o mesmo número formam um)"`
	Limitada        bool                    `json:"limitada" doc:"Apenas os primeiros documentos foram conferidos por completo"`
	Aviso           string                  `json:"aviso,omitempty" required:"false"`
	AvisoLinhas     string                  `json:"aviso_linhas,omitempty" required:"false" doc:"Número presente em linhas não consecutivas: as linhas foram agrupadas em um único documento"`
	AvisoNumeracao  string                  `json:"aviso_numeracao,omitempty" required:"false" doc:"O contador de numeração será avançado (os números da planilha manteriam a sequência a partir deles)"`
	Linhas          []LinhaImportacaoPedido `json:"linhas"`
}

type LinhaImportacaoPedido struct {
	Linha  int      `json:"linha"`
	Nome   string   `json:"nome" doc:"Cliente da linha"`
	Numero string   `json:"numero"`
	Data   string   `json:"data"`
	Item   string   `json:"item"`
	Valor  string   `json:"valor" doc:"Subtotal da linha (quantidade × valor unitário − desconto)"`
	Valida bool     `json:"valida"`
	Erros  []string `json:"erros"`
}

func mensagensImportacao(err error) []string {
	m := cadastros.Mensagens(err)
	sort.Strings(m)
	return m
}

// sugerir parte do mapeamento que a empresa usou da última vez (só as colunas que esta planilha também tem) e completa o resto pelos
// nomes de coluna conhecidos.
func sugerir(salvo map[string]string, colunas []string) (map[string]string, bool) {
	m := map[string]string{}
	usados := map[string]bool{}
	reaproveitado := false
	for _, c := range colunas {
		if campo := salvo[c]; campo != "" && campoPedidoValido(campo) && !usados[campo] {
			m[c], usados[campo], reaproveitado = campo, true, true
		}
	}
	for _, c := range colunas {
		if _, ok := m[c]; ok {
			continue
		}
		n := br.Normalize(c)
		for _, ci := range camposImportPedido {
			if usados[ci.Chave] {
				continue
			}
			for _, sn := range ci.sinonimos {
				if n == sn {
					m[c], usados[ci.Chave] = ci.Chave, true
				}
			}
		}
	}
	return m, reaproveitado
}

func (s *Service) IniciarImportacao(ctx context.Context, etapa, arquivo string, data []byte) (cadastros.Importacao, error) {
	if err := etapaValida(etapa); err != nil {
		return cadastros.Importacao{}, err
	}
	if err := perms.Require(ctx, permImportar(etapa)); err != nil {
		return cadastros.Importacao{}, err
	}
	if err := cadastros.ConferirTamanhoImportacao(data); err != nil {
		return cadastros.Importacao{}, err
	}
	rows, err := cadastros.LerPlanilha(arquivo, data)
	if err != nil {
		return cadastros.Importacao{}, err
	}
	if len(rows)-1 > maxLinhasImportacao {
		return cadastros.Importacao{}, apperr.InvalidMsg(fmt.Sprintf("A planilha tem %d linhas; o limite é %d por importação. Divida o arquivo em partes.", len(rows)-1, maxLinhasImportacao))
	}
	entidade := entidadeImportacao(etapa)
	imp := cadastros.Importacao{ID: uuid.Must(uuid.NewV7()), Entidade: entidade, Arquivo: arquivo, Status: importacao.StatusMapeamento, Colunas: rows[0],
		Campos: camposPedidoLista(), Total: len(rows) - 1, Erros: []cadastros.LinhaErro{}, CriadoEm: time.Now()}
	imp.Amostra = rows[1:min(len(rows), 6)]
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		repo := importacao.Repo{}
		andamento, err := repo.EmAndamento(ctx, tx, entidade)
		if err != nil {
			return err
		}
		if andamento {
			return apperr.Conflict("Há uma importação deste tipo incompleta. Abra o Histórico e use «Continuar» antes de enviar outra planilha.")
		}
		imp.Mapeamento, _ = sugerir(repo.MapeamentoSalvo(ctx, tx, entidade), rows[0])
		return repo.Criar(ctx, tx, importacao.Rascunho{ID: imp.ID, Entidade: entidade, Arquivo: arquivo, Colunas: imp.Colunas,
			Mapeamento: imp.Mapeamento, Linhas: rows[1:], Total: imp.Total})
	})
	return imp, err
}

// carregarImportacaoPedidos lê a importação pelo motor comum; só aceita as de orçamentos e vendas, com a permissão de importar da etapa.
func carregarImportacaoPedidos(ctx context.Context, tx pgx.Tx, id uuid.UUID) (importacao.Registro, string, error) {
	var etapa string
	reg, err := importacao.Repo{}.Ler(ctx, tx, id, func(entidade string) error {
		e, ok := etapaDaImportacao(entidade)
		if !ok {
			return apperr.NotFound("Importação")
		}
		etapa = e
		return perms.Require(ctx, permImportar(e))
	})
	if err != nil {
		return reg, "", err
	}
	reg.Campos = camposPedidoLista()
	reg.Amostra = reg.Linhas[:min(len(reg.Linhas), 5)]
	return reg, etapa, nil
}

func (s *Service) ObterImportacao(ctx context.Context, id uuid.UUID) (cadastros.Importacao, error) {
	var out cadastros.Importacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		reg, _, err := carregarImportacaoPedidos(ctx, tx, id)
		out = reg.Importacao
		return err
	})
	return out, err
}

func (s *Service) HistoricoImportacoes(ctx context.Context, etapa string) ([]cadastros.Importacao, error) {
	if err := etapaValida(etapa); err != nil {
		return nil, err
	}
	if err := perms.Require(ctx, permImportar(etapa)); err != nil {
		return nil, err
	}
	var out []cadastros.Importacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = importacao.Repo{}.Listar(ctx, tx, entidadeImportacao(etapa), 50)
		return err
	})
	return out, err
}

// Limites da importação: a planilha tem até maxLinhasImportacao linhas; a conferência olha a fundo os primeiros docsConferencia
// documentos (o resto só é lido e casado) e a confirmação grava docsPorParte documentos por transação, para a trava da numeração
// não durar minutos. Cada parte tem o seu commit; o estado «importando» e o cursor ficam na importação, então repetir a chamada
// continua de onde parou e nunca duplica.
const (
	maxLinhasImportacao = 2000
	docsConferencia     = 100
	docsPorParte        = 100
)

type opcoesImportacao struct {
	Renumerar bool   `json:"renumerar"`
	Chaves    string `json:"chaves,omitempty"` // hash dos documentos na conferência: a confirmação recusa se a lista mudou
}

// chavesDosDocumentos resume a lista de documentos (linhas, número, cliente, data, itens e erros de leitura). Se um cadastro mudou entre a
// conferência e a confirmação (ou entre as partes), a lista muda e a importação pede para recomeçar em vez de gravar o que não foi conferido.
func chavesDosDocumentos(docs []*docImportado) string {
	var b strings.Builder
	for _, d := range docs {
		fmt.Fprintf(&b, "%v|%s|%s|%s|%v\n", d.linhas, d.in.Data, valorDe(d.in.ClienteID), valorDe(d.in.Numero), len(d.erros))
		for _, it := range d.in.Itens {
			fmt.Fprintf(&b, "%s|%s|%s|%s\n", it.ItemID, valorDe(it.EmbalagemID), it.Quantidade, it.ValorUnit)
		}
	}
	return token.HashHex(b.String())
}

// valorDe imprime o valor apontado (vazio se nil). Imprimir o ponteiro daria o endereço, que muda a cada montagem e quebraria o hash.
func valorDe[T any](p *T) string {
	if p == nil {
		return ""
	}
	return fmt.Sprint(*p)
}

// MapearImportacao grava o mapeamento (na importação e como o último da empresa) e devolve a conferência.
func (s *Service) MapearImportacao(ctx context.Context, id uuid.UUID, mapa map[string]string, renumerar bool) (PreviaImportacaoPedidos, error) {
	var prev PreviaImportacaoPedidos
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		reg, etapa, err := carregarImportacaoPedidos(ctx, tx, id)
		if err != nil {
			return err
		}
		imp, rows := reg.Importacao, reg.Linhas
		if err := importacao.ExigirMapeamento(imp.Status); err != nil {
			return err
		}
		limpo, err := limparMapeamentoPedido(mapa)
		if err != nil {
			return err
		}
		imp.Mapeamento = limpo
		repo := importacao.Repo{}
		if err := repo.SalvarMapeamento(ctx, tx, imp.Entidade, limpo); err != nil {
			return err
		}
		im := s.novoImportador(ctx, tx, etapa, imp, renumerar)
		docs := im.montar(rows)
		ob, _ := json.Marshal(opcoesImportacao{Renumerar: renumerar, Chaves: chavesDosDocumentos(docs)})
		if err := repo.GravarConferencia(ctx, tx, id, limpo, ob, len(docs)); err != nil {
			return err
		}
		prev = PreviaImportacaoPedidos{Total: len(rows), TotalDocumentos: len(docs), Linhas: make([]LinhaImportacaoPedido, len(rows))}
		for i, row := range rows {
			prev.Linhas[i] = im.linhaPrevia(i, row)
		}
		for n, d := range docs {
			erros := d.erros
			if len(erros) == 0 && len(d.in.Itens) == 0 {
				erros = []string{"O documento não tem itens."}
			}
			if len(erros) == 0 && n < docsConferencia {
				erros = s.tentarGravar(ctx, tx, etapa, d, false)
			}
			if n >= docsConferencia {
				prev.Limitada = true
			}
			marcar(&prev, d, erros)
		}
		if len(im.salteados) > 0 {
			prev.AvisoLinhas = fmt.Sprintf("O número %s aparece em linhas não consecutivas; elas foram agrupadas em um só documento.  Confira se não são documentos diferentes com o mesmo número.", strings.Join(im.salteados[:min(len(im.salteados), 5)], ", "))
		}
		if prev.Limitada {
			prev.Aviso = fmt.Sprintf("Os primeiros %d documentos foram conferidos integralmente; nos demais, apenas cliente, produto e datas foram conferidos. Problemas detectados somente na gravação são informados como erro por linha ao final.", docsConferencia)
		}
		return s.avisosDeNumeracao(ctx, tx, etapa, im, docs, renumerar, &prev)
	})
	return prev, err
}

func marcar(prev *PreviaImportacaoPedidos, d *docImportado, erros []string) {
	if len(erros) == 0 {
		prev.Documentos++
	}
	for _, i := range d.linhas {
		l := &prev.Linhas[i]
		l.Erros, l.Valida = erros, len(erros) == 0
		if l.Valida {
			prev.Validas++
		} else {
			prev.Invalidas++
		}
	}
}

// avisosDeNumeracao diz quando a importação empurra o contador de numeração: «o contador vai passar de X para Y». Com «renumerar na
// sequência» os números da planilha não valem, então não há o que avisar.
func (s *Service) avisosDeNumeracao(ctx context.Context, tx pgx.Tx, etapa string, im *importador, docs []*docImportado, renumerar bool, prev *PreviaImportacaoPedidos) error {
	if renumerar {
		return nil
	}
	var maior int64
	for _, d := range docs {
		if d.in.Numero != nil && *d.in.Numero > maior {
			maior = *d.in.Numero
		}
	}
	if maior == 0 {
		return nil
	}
	atual, err := numeracao.Ultimo(ctx, tx, numeracao.Tipo(etapa), authctx.Atual(ctx).LojaID)
	if err != nil {
		return err
	}
	if maior > atual {
		prev.AvisoNumeracao = fmt.Sprintf("O contador de %s será alterado de %d para %d: os próximos documentos criados manualmente continuarão a partir de %d. Se não quiser, marque «Renumerar na sequência».", map[string]string{Orcamento: "orçamentos", Venda: "vendas"}[etapa], atual, maior, maior)
	}
	return nil
}

// tentarGravar roda o gravar do documento num savepoint e devolve os erros (vazio = entrou). gravar=false desfaz o savepoint (conferência).
func (s *Service) tentarGravar(ctx context.Context, tx pgx.Tx, etapa string, d *docImportado, gravar bool) []string {
	var erroPedido error
	conferido := false
	err := db.ComSavepoint(ctx, tx, func(sp pgx.Tx) error {
		// Pedido importado nasce sem reserva (OE-32). As edições seguintes reservam.
		_, _, erroPedido = s.gravar(SemReserva(ctx), sp, etapa, uuid.Nil, d.in, nil)
		if erroPedido == nil && !gravar {
			conferido = true
			return errors.New("desfazer a conferência do pedido")
		}
		return erroPedido
	})
	if erroPedido != nil {
		return mensagensImportacao(erroPedido)
	}
	if err != nil && !conferido {
		return []string{err.Error()}
	}
	return nil
}

// limparMapeamentoPedido confere o mapeamento «coluna → campo» pelo ponto único da planilha (planilha.LimparMapeamento): campos que
// existem, cada um em uma só coluna e os obrigatórios do documento ligados.
func limparMapeamentoPedido(mapa map[string]string) (map[string]string, error) {
	campos := map[string]bool{}
	for _, c := range camposImportPedido {
		campos[c.Chave] = true
	}
	return planilha.LimparMapeamento(mapa, planilha.RegrasMapeamento{
		Campos:              campos,
		MsgCampoInexistente: func(campo string) string { return "Campo desconhecido: " + campo + "." },
		Obrigatorios: []planilha.Obrigatorio{
			{Qualquer: []string{"data"}, Rotulo: "Data"},
			{Qualquer: []string{"cliente_documento", "cliente_codigo", "cliente_nome"}, Mensagem: "Vincule uma coluna ao cliente (CPF/CNPJ, código ou nome)."},
			{Qualquer: []string{"item_codigo", "item_barras", "item_nome"}, Mensagem: "Vincule uma coluna ao produto ou serviço (código, código de barras ou nome)."},
			{Qualquer: []string{"quantidade"}, Rotulo: "Quantidade"},
			{Qualquer: []string{"valor_unit"}, Rotulo: "Valor unitário"},
		},
	})
}

// ConfirmarImportacao grava a próxima parte (até docsPorParte documentos) numa transação própria e devolve o andamento. Enquanto
// houver documentos, o status é «importando» e quem chama repete a chamada; na última parte vira «concluida». Repetir uma importação
// concluída devolve o resultado dela (não grava nada). Duas chamadas ao mesmo tempo se serializam pela trava da linha.
func (s *Service) ConfirmarImportacao(ctx context.Context, id uuid.UUID) (cadastros.Importacao, error) {
	var out cadastros.Importacao
	var mudou bool // os cadastros mudaram com a importação pela metade: ela foi encerrada com erro (o commit vale) e a chamada responde 409
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		repo := importacao.Repo{}
		if err := repo.Travar(ctx, tx, id); err != nil {
			return err
		}
		reg, etapa, err := carregarImportacaoPedidos(ctx, tx, id)
		if err != nil {
			return err
		}
		imp, rows := reg.Importacao, reg.Linhas
		if imp.Status == importacao.StatusConcluida {
			out = imp
			return nil
		}
		if imp.Status != importacao.StatusMapeamento && imp.Status != importacao.StatusImportando {
			return apperr.Conflict("Esta importação não pode ser continuada.")
		}
		if _, err := limparMapeamentoPedido(imp.Mapeamento); err != nil {
			return err
		}
		var op opcoesImportacao
		if err := db.DecodificarJSON(reg.Opcoes, &op, "importacoes.opcoes"); err != nil {
			return err
		}
		im := s.novoImportador(ctx, tx, etapa, imp, op.Renumerar)
		docs := im.montar(rows)
		if op.Chaves != "" && op.Chaves != chavesDosDocumentos(docs) {
			if imp.Status == importacao.StatusImportando {
				// pela metade e sem como continuar: encerra (e confirma) para não travar o envio de outra planilha do mesmo tipo
				mudou = true
				return repo.Encerrar(ctx, tx, id)
			}
			return apperr.Conflict(msgCadastrosMudaram)
		}
		imp.Processadas = min(imp.Processadas, len(docs))
		ate := min(imp.Processadas+docsPorParte, len(docs))
		ok := 0
		for _, d := range docs[imp.Processadas:ate] {
			erros := d.erros
			if len(erros) == 0 && len(d.in.Itens) == 0 {
				erros = []string{"O documento não tem itens."}
			}
			if len(erros) == 0 {
				erros = s.tentarGravar(ctx, tx, etapa, d, true)
			}
			if len(erros) == 0 {
				ok++
				continue
			}
			for _, i := range d.linhas {
				imp.Erros = append(imp.Erros, cadastros.LinhaErro{Linha: i + 2, Nome: texto.PrimeiroSemAparar(im.valor(rows[i], "cliente_nome"), im.valor(rows[i], "cliente_documento")), Erros: erros})
			}
		}
		if err := repo.GravarParte(ctx, tx, id, importacao.Parte{Importados: ok, Processadas: ate, TotalDocumentos: len(docs), Erros: imp.Erros, Ultima: ate >= len(docs)}); err != nil {
			return err
		}
		novo, _, err := carregarImportacaoPedidos(ctx, tx, id)
		out = novo.Importacao
		return err
	})
	if err == nil && mudou {
		return out, apperr.Conflict(msgCadastrosMudaram + " Esta importação foi encerrada.")
	}
	return out, err
}

const msgCadastrosMudaram = "Os cadastros (clientes, produtos ou situações) mudaram depois da conferência. Envie a planilha novamente para nova conferência; o que já foi salvo é mantido."

// docImportado é um documento montado de uma ou mais linhas da planilha.
type docImportado struct {
	linhas []int // índices em rows
	in     PedidoInput
	erros  []string
}

type importador struct {
	ctx       context.Context
	tx        pgx.Tx
	etapa     string
	renumerar bool
	col       map[string]int // campo -> índice da coluna
	clientes  map[string]resolvido
	itens     map[string]resolvido
	sits      map[string]uuid.UUID
	salteados []string // números cujas linhas não são seguidas
}

type resolvido struct {
	id  uuid.UUID
	emb *uuid.UUID // código de barras de embalagem: quantidade e valor da linha são da embalagem
	err string
}

func (s *Service) novoImportador(ctx context.Context, tx pgx.Tx, etapa string, imp cadastros.Importacao, renumerar bool) *importador {
	im := &importador{ctx: ctx, tx: tx, etapa: etapa, renumerar: renumerar, col: map[string]int{}, clientes: map[string]resolvido{}, itens: map[string]resolvido{}, sits: map[string]uuid.UUID{}}
	for i, c := range imp.Colunas {
		if campo := imp.Mapeamento[c]; campo != "" {
			im.col[campo] = i
		}
	}
	return im
}

func (im *importador) valor(row []string, campo string) string {
	if i, ok := im.col[campo]; ok && i < len(row) {
		return strings.TrimSpace(row[i])
	}
	return ""
}

func (im *importador) linhaPrevia(i int, row []string) LinhaImportacaoPedido {
	return LinhaImportacaoPedido{Linha: i + 2, Numero: im.valor(row, "numero"), Data: im.valor(row, "data"), Erros: []string{},
		Item: texto.PrimeiroSemAparar(im.valor(row, "item_nome"), im.valor(row, "item_codigo"), im.valor(row, "item_barras")),
		Nome: texto.PrimeiroSemAparar(im.valor(row, "cliente_nome"), im.valor(row, "cliente_documento"), im.valor(row, "cliente_codigo"))}
}

// cliente acha o cliente da linha pelo mesmo critério de Cadastros (`cadastros.PessoaPorCodigoOuNome`): CPF/CNPJ, código e nome.
func (im *importador) cliente(row []string) resolvido {
	doc, cod, nome := im.valor(row, "cliente_documento"), im.valor(row, "cliente_codigo"), im.valor(row, "cliente_nome")
	chave := br.Doc(doc) + "|" + cod + "|" + strings.ToLower(nome)
	if r, ok := im.clientes[chave]; ok {
		return r
	}
	r := resolvido{}
	id, achou, err := cadastros.PessoaPorCodigoOuNome(im.ctx, im.tx, cadastros.Cliente, doc, cod, nome)
	switch {
	case err != nil:
		r.err = texto.PrimeiroSemAparar(strings.Join(mensagensImportacao(err), " "), err.Error())
	case !achou:
		quem := texto.PrimeiroSemAparar(nome, br.FormatDoc(br.Doc(doc)), cod)
		if quem == "" {
			r.err = "Informe o cliente (CPF/CNPJ, código ou nome)."
		} else {
			r.err = "Cliente não encontrado: " + quem + ". Cadastre-o antes de importar."
		}
	default:
		r.id = id
	}
	im.clientes[chave] = r
	return r
}

// item acha o produto ou serviço da linha pelo mesmo critério da leitura de código (`itens.ItemDaPlanilha`, que cobre o código de
// barras de embalagem), com o código interno e o nome como reserva.
func (im *importador) item(row []string) resolvido {
	cod, barras, nome := im.valor(row, "item_codigo"), im.valor(row, "item_barras"), im.valor(row, "item_nome")
	chave := cod + "|" + barras + "|" + strings.ToLower(nome)
	if r, ok := im.itens[chave]; ok {
		return r
	}
	r := resolvido{}
	it, achou, err := itens.ItemDaPlanilha(im.ctx, im.tx, cod, barras, nome)
	switch {
	case err != nil:
		r.err = texto.PrimeiroSemAparar(strings.Join(mensagensImportacao(err), " "), err.Error())
	case !achou:
		r.err = "Produto ou serviço não encontrado: " + texto.PrimeiroSemAparar(cod, barras, nome) + "."
		if cod == "" && barras == "" && nome == "" {
			r.err = "Informe o produto ou serviço (código, código de barras ou nome)."
		}
	default:
		r.id, r.emb = it.ItemID, it.EmbalagemID
	}
	im.itens[chave] = r
	return r
}

func (im *importador) situacao(nome string) (*uuid.UUID, string) {
	if nome == "" {
		return nil, ""
	}
	chave := br.Normalize(nome)
	if id, ok := im.sits[chave]; ok {
		if id == uuid.Nil {
			return nil, "Situação \"" + nome + "\" não encontrada."
		}
		return &id, ""
	}
	var id uuid.UUID
	rows, err := im.tx.Query(im.ctx, `SELECT id, nome FROM situacoes_pedido WHERE etapa = $1`, im.etapa)
	if err == nil {
		for rows.Next() {
			var sid uuid.UUID
			var sn string
			if rows.Scan(&sid, &sn) == nil && br.Normalize(sn) == chave {
				id = sid
			}
		}
		rows.Close()
		if rows.Err() != nil {
			return nil, "Não foi possível consultar as situações."
		}
	}
	im.sits[chave] = id
	if id == uuid.Nil {
		return nil, "Situação \"" + nome + "\" não encontrada."
	}
	return &id, ""
}

func dinheiroPlanilha(s string) string {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "R$"))
	if strings.Contains(s, ",") {
		s = num.Normalizar(s)
	}
	return s
}

// montar agrupa as linhas em documentos e monta o PedidoInput de cada um, juntando os erros de leitura. Linhas com o mesmo número
// formam um documento (cliente e data têm de ser os mesmos); número repetido que não bate é erro das linhas, não um segundo documento.
func (im *importador) montar(rows [][]string) []*docImportado {
	var docs []*docImportado
	porNumero := map[string]*docImportado{}
	var ultimo *docImportado
	for i, row := range rows {
		num := im.valor(row, "numero")
		var d *docImportado
		if num != "" {
			d = porNumero[num]
		}
		novo := d == nil
		if !novo && ultimo != d {
			if !slices.Contains(im.salteados, num) {
				im.salteados = append(im.salteados, num)
			}
		}
		if novo {
			d = &docImportado{}
			docs = append(docs, d)
			if num != "" {
				porNumero[num] = d
			}
		}
		d.linhas = append(d.linhas, i)
		ultimo = d
		err := func(msg string) { d.erros = append(d.erros, fmt.Sprintf("Linha %d: %s", i+2, msg)) }

		cli := im.cliente(row)
		if cli.err != "" {
			err(cli.err)
		}
		data, ok := cadastros.DataDaPlanilha(im.valor(row, "data"))
		if !ok || data == "" {
			err("Data inválida ou vazia (use DD/MM/AAAA).")
		}
		if novo {
			d.in = PedidoInput{importado: true, Data: data, Condicao: "sem", Observacoes: im.valor(row, "observacoes"), Frete: dinheiroPlanilha(im.valor(row, "frete"))}
			if cli.err == "" {
				d.in.ClienteID = &cli.id
			}
			if num != "" {
				n, e := strconv.ParseInt(num, 10, 64)
				switch {
				case e != nil || n <= 0:
					err("Número do documento inválido: " + num + ".")
				case im.renumerar:
					d.in.ObservacoesInternas = "Importado da planilha, nº original " + num + "."
				default:
					d.in.Numero = &n
				}
			}
			sit, msg := im.situacao(im.valor(row, "situacao"))
			if msg != "" {
				err(msg)
			}
			d.in.SituacaoID = sit
		} else if cli.err == "" && (d.in.ClienteID == nil || *d.in.ClienteID != cli.id) {
			err("O número " + num + " aparece com clientes diferentes no arquivo.")
		} else if data != d.in.Data {
			err("O número " + num + " aparece com datas diferentes no arquivo.")
		}
		it := im.item(row)
		if it.err != "" {
			err(it.err)
			continue
		}
		qtd, valor := dinheiroPlanilha(im.valor(row, "quantidade")), dinheiroPlanilha(im.valor(row, "valor_unit"))
		if qtd == "" || valor == "" {
			err("Informe a quantidade e o valor unitário.")
			continue
		}
		d.in.Itens = append(d.in.Itens, PedidoItemInput{ItemID: it.id, EmbalagemID: it.emb, Quantidade: qtd, ValorUnit: valor, Desconto: dinheiroPlanilha(im.valor(row, "desconto")), DescontoTipo: "valor"})
	}
	return docs
}

// ModeloImportacao é a planilha de exemplo: uma linha por item; as duas primeiras linhas são o mesmo documento.
func (s *Service) ModeloImportacao(ctx context.Context, etapa string) ([]byte, string, error) {
	if err := etapaValida(etapa); err != nil {
		return nil, "", err
	}
	if err := perms.Require(ctx, permImportar(etapa)); err != nil {
		return nil, "", err
	}
	header := []string{"Número", "Data", "CPF/CNPJ do cliente", "Nome do cliente", "Código do produto", "Quantidade", "Valor unitário", "Desconto", "Frete", "Situação", "Observações"}
	ex := [][]string{
		{"1001", "05/03/2026", "04.221.987/0001-25", "Mercadinho Bom Preço", "P-001", "2", "25,90", "", "10,00", "", "Pedido do balcão"},
		{"1001", "05/03/2026", "04.221.987/0001-25", "Mercadinho Bom Preço", "P-002", "1", "120,00", "5,00", "", "", ""},
		{"1002", "07/03/2026", "123.456.789-09", "Ana Paula Ribeiro", "P-001", "3", "25,90", "", "", "", ""},
	}
	b, err := planilha.ToXLSX("Modelo", header, ex)
	return b, "modelo-" + map[string]string{Orcamento: "orcamentos", Venda: "vendas"}[etapa] + ".xlsx", err
}
