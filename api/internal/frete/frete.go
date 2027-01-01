// Package frete cota o frete de uma venda ou orçamento (ME-01): CEP da loja de origem, CEP de destino e peso e medidas dos produtos,
// pelos conectores de transporte conectados na Central de integrações (Melhor Envio, Correios…), todos de uma vez. Um só service: HTTP e MCP (cotar_frete)
// chamam o mesmo Cotar. Cotar não grava nada nem compra etiqueta; quem escolhe o serviço é a tela, que preenche o valor do frete.
package frete

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// PermVer: quem vê vendas ou orçamentos pode cotar o frete deles.
const PermVer = "vendas.vendas.ver|vendas.orcamentos.ver"

// Volume é uma caixa da cotação (kg e cm), neutra de provedor.
type Volume struct {
	PesoKg, LarguraCm, AlturaCm, ComprimentoCm decimal.Decimal
	Quantidade                                 int
	Seguro                                     decimal.Decimal // valor declarado por unidade (0 = sem seguro)
}

// Pedido é o que qualquer provedor precisa para cotar.
type Pedido struct {
	CEPOrigem, CEPDestino string // só dígitos
	Volumes               []Volume
	// Dados para o frete próprio (FRT-02), que decide pela loja, pela cidade e pelo bairro do destino e pelo valor do pedido.
	LojaID      uuid.UUID
	CidadeIBGE  string // vazio = não informada (regras de cidade e bairro não valem)
	Bairro      string
	ValorPedido decimal.Decimal // valor da mercadoria (frete grátis acima de X); zero = não informado
}

// Opcao é um serviço cotado (Correios PAC, SEDEX, Jadlog…), neutro de provedor.
type Opcao struct {
	Provedor       string // preenchido pelo service (id do cartão na Central)
	ServicoID      string
	Servico        string
	Transportadora string
	Preco          decimal.Decimal
	PrazoMin       int
	PrazoMax       int
	Erro           string // o serviço não atende o trecho ou as medidas
}

// Erros neutros: o adaptador de cada provedor traduz os dele para estes, e o service não precisa conhecer o provedor.
var (
	// ErrCredencial: o provedor recusou o acesso (token inválido, vencido ou revogado): a conexão precisa ser refeita.
	ErrCredencial = errors.New("o provedor recusou o acesso")
	// ErrDados: o provedor não aceitou os dados da cotação (CEP, peso ou medidas).
	ErrDados = errors.New("o provedor não aceitou os dados da cotação")
)

// Conta é a conexão do provedor que vai cotar: as credenciais abertas (nunca vão a log nem à resposta), o ambiente e a configuração
// da conexão (por exemplo, os serviços dos Correios que a empresa quer ver).
type Conta struct {
	Credenciais integracoes.Credenciais
	Ambiente    string
	Config      map[string]any
}

// Cotador é o provedor de cotação. O Melhor Envio (melhorenvio.Cotador) e os Correios (correios.Cotador) implementam esta interface;
// outros entram do mesmo jeito, sem mudar o service nem a tela. Provedor é o id do cartão na Central; Nome, o que a tela mostra.
type Cotador interface {
	Provedor() string
	Nome() string
	Cotar(ctx context.Context, c Conta, p Pedido) ([]Opcao, error)
}

// ComPrazoProprio (opcional) é o prazo próprio do provedor; sem ele vale PrazoCotacao. O Melhor Envio espera até 25 s, como o cliente HTTP dele.
type ComPrazoProprio interface{ Prazo() time.Duration }

// ComArtigo (opcional) dá o artigo do nome nas frases («o» Melhor Envio, «os» Correios); sem ele a frase usa só o nome, no singular.
type ComArtigo interface{ Artigo() string }

func (s *Service) prazoDe(c Cotador) time.Duration {
	if s.forcado > 0 {
		return s.forcado
	}
	if p, ok := c.(ComPrazoProprio); ok && p.Prazo() > 0 {
		return p.Prazo()
	}
	return PrazoCotacao
}

// frase monta o nome do provedor nas mensagens: sujeito («O Melhor Envio»), «do Melhor Envio» e a concordância do verbo.
type frase struct{ nome, artigo string }

func fraseDe(c Cotador) frase {
	f := frase{nome: c.Nome()}
	if a, ok := c.(ComArtigo); ok {
		f.artigo = a.Artigo()
	}
	return f
}

func (f frase) sujeito() string {
	if f.artigo == "" {
		return f.nome
	}
	return texto.Capitalizar(f.artigo) + " " + f.nome
}

func (f frase) de() string {
	switch f.artigo {
	case "o":
		return "do " + f.nome
	case "os":
		return "dos " + f.nome
	}
	return "de " + f.nome
}

// v escolhe a forma do verbo: singular ou plural («está»/«estão»).
func (f frase) v(sing, plur string) string {
	if f.artigo == "os" {
		return plur
	}
	return sing
}

// PrazoCotacao é quanto o service espera pelos provedores antes de seguir com quem já respondeu.
const PrazoCotacao = 12 * time.Second

type Service struct {
	db        *db.DB
	integ     *integracoes.Service
	cotadores []Cotador
	forcado   time.Duration // testes: vale para todos os provedores
}

// New liga o service à Central (conexão e credenciais) e aos conectores de cotação, na ordem de preferência para o desempate.
// A entrega própria (FRT-02) entra sozinha no fim da lista. Sem nenhum conector conectado nem regra de frete, Cotar explica.
func New(d *db.DB, integ *integracoes.Service, cotadores ...Cotador) *Service {
	var cs []Cotador
	for _, c := range cotadores {
		if c != nil {
			cs = append(cs, c)
		}
	}
	cs = append(cs, Propria{DB: d}) // FRT-02: o frete próprio da loja fecha a lista; só entra na cotação com regra ativa
	return &Service{db: d, integ: integ, cotadores: cs}
}

// ComPrazo troca o prazo de todos os provedores (testes).
func (s *Service) ComPrazo(prazo time.Duration) *Service {
	s.forcado = prazo
	return s
}

// FreteItem é um produto do pedido: o peso e as medidas vêm do cadastro dele.
type FreteItem struct {
	ItemID     uuid.UUID `json:"item_id" doc:"Produto do pedido"`
	Quantidade string    `json:"quantidade" doc:"Quantidade do pedido (decimal); fração é arredondada para cima"`
}

// FretePacote é a caixa informada à mão (kg e cm). Quando vem, vale no lugar dos produtos.
type FretePacote struct {
	PesoKg        string `json:"peso_kg" doc:"Peso da caixa em kg (decimal)"`
	LarguraCm     string `json:"largura_cm" doc:"Largura da caixa em cm"`
	AlturaCm      string `json:"altura_cm" doc:"Altura da caixa em cm"`
	ComprimentoCm string `json:"comprimento_cm" doc:"Comprimento da caixa em cm"`
}

type FreteCotarIn struct {
	CEPDestino     string       `json:"cep_destino" minLength:"8" maxLength:"9" doc:"CEP do cliente (com ou sem hífen)" jsonschema:"CEP do cliente (com ou sem hífen)"`
	LojaID         *uuid.UUID   `json:"loja_id,omitempty" required:"false" doc:"Loja de origem (o CEP dela é o de origem). Vazio: a loja ativa" jsonschema:"Loja de origem (o CEP dela é o de origem). Vazio: a loja ativa"`
	Itens          []FreteItem  `json:"itens,omitempty" required:"false" maxItems:"200" doc:"Produtos do pedido; o peso e as medidas vêm do cadastro" jsonschema:"Produtos do pedido; o peso e as medidas vêm do cadastro"`
	Pacote         *FretePacote `json:"pacote,omitempty" required:"false" doc:"Caixa informada manualmente; vale no lugar dos itens" jsonschema:"Caixa informada manualmente; vale no lugar dos itens"`
	ValorDeclarado string       `json:"valor_declarado,omitempty" required:"false" doc:"Valor da mercadoria para o seguro (opcional)" jsonschema:"Valor da mercadoria para o seguro (opcional)"`
	CidadeIBGE     string       `json:"cidade_ibge,omitempty" required:"false" maxLength:"7" doc:"Código IBGE da cidade de entrega (7 números); o frete próprio por cidade ou bairro exige esse código. O endereço do CEP traz o código em /consultas/cep/{cep}" jsonschema:"Código IBGE da cidade de entrega (7 números); o frete próprio por cidade ou bairro exige esse código. O endereço do CEP traz o código em /consultas/cep/{cep}"`
	Bairro         string       `json:"bairro,omitempty" required:"false" maxLength:"80" doc:"Bairro de entrega, para as regras de frete próprio por bairro" jsonschema:"Bairro de entrega, para as regras de frete próprio por bairro"`
	ValorPedido    string       `json:"valor_pedido,omitempty" required:"false" doc:"Valor da mercadoria do pedido, para a regra de frete grátis acima de um valor do frete próprio (não é tratado como seguro)" jsonschema:"Valor da mercadoria do pedido, para a regra de frete grátis acima de um valor do frete próprio (não é tratado como seguro)"`
}

type FreteOpcao struct {
	Provedor       string `json:"provedor" doc:"Provedor da cotação (id do cartão na Central: me = Melhor Envio, correios = Correios, jadlog = Jadlog)"`
	ProvedorNome   string `json:"provedor_nome" doc:"Nome do provedor para a tela"`
	ServicoID      string `json:"servico_id" doc:"Id do serviço no provedor"`
	Servico        string `json:"servico" doc:"Ex.: PAC, SEDEX, .Package"`
	Transportadora string `json:"transportadora"`
	Valor          string `json:"valor" doc:"Preço do frete (decimal, 2 casas)"`
	PrazoMinDias   int    `json:"prazo_min_dias"`
	PrazoMaxDias   int    `json:"prazo_max_dias"`
	Prazo          string `json:"prazo" doc:"Texto para a tela, ex.: «6 a 8 dias úteis»"`
	Disponivel     bool   `json:"disponivel" doc:"Falso: o serviço não atende este trecho ou estas medidas (veja erro)"`
	Erro           string `json:"erro,omitempty"`
}

type FreteCotacao struct {
	CEPOrigem  string       `json:"cep_origem"`
	CEPDestino string       `json:"cep_destino"`
	Provedor   string       `json:"provedor" doc:"Provedores que responderam, separados por vírgula (me = Melhor Envio, correios = Correios, jadlog = Jadlog)"`
	Ambiente   string       `json:"ambiente" enum:"producao,sandbox"`
	Opcoes     []FreteOpcao `json:"opcoes" doc:"Dos provedores juntos, do mais barato ao mais caro (empate: o menor prazo); os que não atendem ficam no final"`
	Avisos     []string     `json:"avisos"`
}

// CodigoConexao identifica (no campo type do problema) o conflito «a conexão do provedor falta ou precisa ser refeita»: a tela
// oferece o caminho até a Central de integrações só para ele.
const CodigoConexao = "frete-conexao"

func semConexao(msg string) error {
	return apperr.ConflictCode(CodigoConexao, msg)
}

func cep(s string) (string, bool) {
	d := br.Digits(s)
	return d, len(d) == 8
}

// positivo lê o número digitado por num.Texto («1.234,56» ou «1234.56»; DUP-121) e diz se é maior que zero.
func positivo(s string) (decimal.Decimal, bool) {
	d, ok := num.Texto(s)
	return d, ok && d.IsPositive()
}

// Cotar devolve os serviços e preços de todos os provedores conectados na Central (Melhor Envio, Correios…), em paralelo e com
// prazo, do mais barato ao mais caro. Exige vendas.vendas.ver ou vendas.orcamentos.ver e ao menos um provedor conectado. Um
// provedor que falha não derruba os outros: vira um aviso na resposta. Com um provedor só, o erro dele é o erro da cotação.
func (s *Service) Cotar(ctx context.Context, in FreteCotarIn) (FreteCotacao, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return FreteCotacao{}, err
	}
	destino, ok := cep(in.CEPDestino)
	if !ok {
		return FreteCotacao{}, apperr.Invalid(map[string]string{"cep_destino": "Informe o CEP de entrega com 8 números."})
	}
	var declarado decimal.Decimal
	if strings.TrimSpace(in.ValorDeclarado) != "" {
		d, ok := positivo(in.ValorDeclarado)
		if !ok {
			return FreteCotacao{}, apperr.Invalid(map[string]string{"valor_declarado": "Valor declarado inválido."})
		}
		declarado = d
	}
	var valorPedido decimal.Decimal
	if strings.TrimSpace(in.ValorPedido) != "" {
		d, ok := positivo(in.ValorPedido)
		if !ok {
			return FreteCotacao{}, apperr.Invalid(map[string]string{"valor_pedido": "Valor do pedido inválido."})
		}
		valorPedido = d
	}
	cidade := br.Digits(in.CidadeIBGE)
	if cidade != "" && len(cidade) != 7 {
		return FreteCotacao{}, apperr.Invalid(map[string]string{"cidade_ibge": "O código IBGE da cidade tem 7 números."})
	}
	if len(s.cotadores) == 0 {
		return FreteCotacao{}, apperr.Conflict("Nenhum provedor de frete está disponível neste servidor. Veja Configurações › Integrações.")
	}
	var origem string
	var lojaOrigem uuid.UUID
	var vols []Volume
	var avisos []string
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var lojaIn uuid.UUID
		if in.LojaID != nil {
			lojaIn = *in.LojaID
			f := apperr.Fields{}
			if err := db.ConferirIds(ctx, tx, f, "loja_id", db.Lojas, "A loja não existe.", lojaIn); err != nil {
				return err
			}
			if err := f.Err(); err != nil {
				return err
			}
		}
		loja, err := perms.LojaAlvo(ctx, tx, lojaIn)
		if err != nil {
			return err
		}
		var raw string
		if err := tx.QueryRow(ctx, `SELECT coalesce(cep, '') FROM fiscal_lojas WHERE loja_id = $1`, loja).Scan(&raw); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		o, ok := cep(raw)
		if !ok {
			return apperr.Conflict("A loja de origem não tem CEP cadastrado. Informe em Configurações › Empresa.")
		}
		origem, lojaOrigem = o, loja
		vols, avisos, err = volumesDe(ctx, tx, in, declarado)
		return err
	}); err != nil {
		return FreteCotacao{}, err
	}

	// provedores com conexão: os sem conexão ficam de fora em silêncio, desde que algum outro esteja conectado
	var vez []tentativa
	var semCon error
	for _, c := range s.cotadores {
		if _, ok := c.(Local); ok { // sem conexão na Central: sempre consultado; sem regra que sirva, não responde (não conta como provedor)
			vez = append(vez, tentativa{c: c})
			continue
		}
		con, err := s.conexao(ctx, c)
		if err != nil {
			var ae *apperr.Error
			if errors.As(err, &ae) && ae.Code == CodigoConexao {
				if semCon == nil {
					semCon = err
				}
				continue
			}
			return FreteCotacao{}, err
		}
		vez = append(vez, tentativa{c: c, con: con})
	}
	if len(vez) == 0 {
		if semCon == nil {
			semCon = apperr.Conflict("Nenhum provedor de frete está disponível neste servidor. Veja Configurações › Integrações.")
		}
		return FreteCotacao{}, semCon
	}

	ped := Pedido{CEPOrigem: origem, CEPDestino: destino, Volumes: vols, LojaID: lojaOrigem, CidadeIBGE: cidade, Bairro: strings.TrimSpace(in.Bairro), ValorPedido: valorPedido}
	res := s.cotarTodos(ctx, vez, ped)

	out := FreteCotacao{CEPOrigem: origem, CEPDestino: destino, Ambiente: "producao", Opcoes: []FreteOpcao{}, Avisos: avisos}
	if out.Avisos == nil {
		out.Avisos = []string{}
	}
	var todas []FreteOpcao
	var ids []string
	var erros []error
	for i, r := range res {
		c, con := vez[i].c, vez[i].con
		fr := fraseDe(c)
		nome := fr.nome
		switch {
		case errors.Is(r.err, integracoes.ErrReconectar):
			erros = append(erros, semConexao("A autorização "+fr.de()+" expirou: reconecte em Configurações › Integrações › "+nome+"."))
		case errors.Is(r.err, ErrCredencial):
			s.integ.MarcarErro(ctx, con.ID, "reconectar", fr.sujeito()+" "+fr.v("recusou", "recusaram")+" o acesso: conecte a conta novamente.")
			erros = append(erros, semConexao(fr.sujeito()+" "+fr.v("recusou", "recusaram")+" o acesso. Reconecte em Configurações › Integrações › "+nome+"."))
		case errors.Is(r.err, ErrDados):
			erros = append(erros, apperr.InvalidMsg(fr.sujeito()+" "+fr.v("não aceitou", "não aceitaram")+" os dados da cotação: confira os CEPs e o peso e as medidas dos produtos."))
		case r.err != nil:
			erros = append(erros, apperr.Conflict("Não foi possível cotar agora: "+r.err.Error()+"."))
		default:
			erros = append(erros, nil)
			if _, local := c.(Local); local {
				if len(r.ops) == 0 {
					continue // frete próprio sem regra para este destino: não aparece nem conta como provedor que respondeu
				}
			} else {
				s.integ.MarcarSync(ctx, con.ID)
			}
			ids = append(ids, c.Provedor())
			if con.Ambiente == "sandbox" {
				out.Ambiente = "sandbox"
			}
			for _, o := range r.ops {
				todas = append(todas, FreteOpcao{Provedor: c.Provedor(), ProvedorNome: nome, ServicoID: o.ServicoID, Servico: o.Servico, Transportadora: o.Transportadora, Valor: o.Preco.StringFixed(2),
					PrazoMinDias: o.PrazoMin, PrazoMaxDias: o.PrazoMax, Prazo: prazoTexto(o.PrazoMin, o.PrazoMax), Disponivel: o.Erro == "", Erro: o.Erro})
			}
		}
	}
	if len(ids) == 0 {
		for _, e := range erros {
			if e != nil {
				return FreteCotacao{}, e
			}
		}
		// ninguém respondeu (só o frete próprio, sem regra para o destino): o convite é o de sempre (regra 11)
		if semCon == nil {
			semCon = apperr.Conflict("Nenhum provedor de frete está disponível neste servidor. Veja Configurações › Integrações.")
		}
		return FreteCotacao{}, semCon
	}
	// quem falhou vira aviso quando outro provedor respondeu
	for i, e := range erros {
		if e != nil {
			out.Avisos = append(out.Avisos, avisoDe(vez[i].c.Nome(), e))
		}
	}
	out.Provedor = strings.Join(ids, ",")
	out.Opcoes = ordenar(todas)
	return out, nil
}

func avisoDe(nome string, err error) string {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		if ae.Code == CodigoConexao {
			return ae.Msg
		}
		return nome + ": " + strings.TrimSuffix(strings.TrimPrefix(ae.Msg, "Não foi possível cotar agora: "), ".") + "."
	}
	return nome + " não respondeu."
}

// ordenar põe os serviços que atendem do mais barato ao mais caro (empate: o prazo menor) e os que não atendem no fim.
func ordenar(ops []FreteOpcao) []FreteOpcao {
	sort.SliceStable(ops, func(i, j int) bool {
		a, b := ops[i], ops[j]
		if a.Disponivel != b.Disponivel {
			return a.Disponivel
		}
		if !a.Disponivel {
			return false
		}
		va := num.DecOuZero(a.Valor)
		vb := num.DecOuZero(b.Valor)
		if c := va.Cmp(vb); c != 0 {
			return c < 0
		}
		return prazoOrdem(a.PrazoMaxDias) < prazoOrdem(b.PrazoMaxDias)
	})
	return ops
}

// prazoOrdem manda o serviço sem prazo informado para depois dos que têm.
func prazoOrdem(max int) int {
	if max <= 0 {
		return 1 << 30
	}
	return max
}

type tentativa struct {
	c   Cotador
	con integracoes.ConexaoInfo
}

type resultado struct {
	ops []Opcao
	err error
}

// cotarTodos consulta os provedores ao mesmo tempo, cada um dentro do prazo dele; espera até o maior prazo (ou o fim do contexto de
// quem chamou). Quem não responde a tempo fica com erro; resultado já pronto nunca se perde.
func (s *Service) cotarTodos(ctx context.Context, vez []tentativa, ped Pedido) []resultado {
	var maior time.Duration
	for _, t := range vez {
		maior = max(maior, s.prazoDe(t.c))
	}
	cx, cancela := context.WithTimeout(ctx, maior+time.Second) // folga: o prazo de cada provedor já corta antes
	defer cancela()
	type volta struct {
		i int
		r resultado
	}
	ch := make(chan volta, len(vez))
	for i, t := range vez {
		jobs.Go(cx, "frete: cotação", func() {
			cp, cancelaUm := context.WithTimeout(cx, s.prazoDe(t.c))
			defer cancelaUm()
			ch <- volta{i, s.cotarUm(cp, t, ped)}
		})
	}
	res := make([]resultado, len(vez))
	feito := make([]bool, len(vez))
espera:
	for range vez {
		select {
		case v := <-ch:
			res[v.i], feito[v.i] = v.r, true
		case <-cx.Done():
			break espera
		}
	}
	for { // o que já chegou enquanto o prazo estourava
		select {
		case v := <-ch:
			res[v.i], feito[v.i] = v.r, true
			continue
		default:
		}
		break
	}
	for i := range res {
		if !feito[i] {
			res[i] = resultado{err: errors.New("excedeu o tempo de resposta")}
		}
	}
	return res
}

func (s *Service) cotarUm(ctx context.Context, t tentativa, ped Pedido) (r resultado) {
	defer jobs.Proteger(ctx, "frete: pânico no provedor", func(any) {
		r = resultado{err: errors.New("falha inesperada no provedor")}
	})
	defer func() {
		if errors.Is(r.err, context.DeadlineExceeded) {
			r = resultado{err: errors.New("excedeu o tempo de resposta")}
		}
	}()
	if _, local := t.c.(Local); local { // frete próprio: calcula com as regras da empresa, sem credencial
		ops, err := t.c.Cotar(ctx, Conta{}, ped)
		return resultado{ops: ops, err: err}
	}
	tok, err := s.integ.Token(ctx, t.con.ID)
	if err != nil {
		return resultado{err: err}
	}
	ops, err := t.c.Cotar(ctx, Conta{Credenciais: tok.Credenciais, Ambiente: t.con.Ambiente, Config: tok.Conexao.Config}, ped)
	if err != nil {
		return resultado{err: err}
	}
	return resultado{ops: ops}
}

func prazoTexto(min, max int) string {
	switch {
	case max <= 0:
		return ""
	case min <= 0 || min == max:
		return texto.Plural(max, "dia útil", "dias úteis")
	}
	return fmt.Sprintf("%d a %s", min, texto.Plural(max, "dia útil", "dias úteis"))
}

// conexao escolhe a conexão do provedor: a conectada mais antiga; se só houver conexão a refazer, avisa.
func (s *Service) conexao(ctx context.Context, c Cotador) (integracoes.ConexaoInfo, error) {
	fr := fraseDe(c)
	nome := fr.nome
	cs, err := s.integ.ConexoesAtivas(ctx, c.Provedor())
	if err != nil {
		return integracoes.ConexaoInfo{}, err
	}
	for _, x := range cs {
		if x.Estado == "conectada" || x.Estado == "erro" {
			return x, nil
		}
	}
	if len(cs) > 0 {
		return integracoes.ConexaoInfo{}, semConexao("A autorização " + fr.de() + " expirou: reconecte em Configurações › Integrações › " + nome + ".")
	}
	return integracoes.ConexaoInfo{}, semConexao(fr.sujeito() + " " + fr.v("não está conectado", "não estão conectados") + ". Conecte em Configurações › Integrações › " + nome + ".")
}

// maxUnidadesItem é o teto da quantidade de um item na cotação (ROB-130).
const maxUnidadesItem = 100_000

var msgUnidadesDemais = fmt.Sprintf("A cotação aceita até %s unidades por item.", br.MilharInt(maxUnidadesItem))

// unidadesDe lê a quantidade de um item e a arredonda para cima, em unidades inteiras; msg preenchida é a recusa. O teto é
// conferido ainda em decimal: IntPart de um número grande demais dá a volta (18446744073709551617 virava 1).
func unidadesDe(s string) (n int, msg string) {
	q, ok := positivo(s)
	if !ok {
		return 0, num.MsgQuantidadePositiva
	}
	if q.GreaterThan(decimal.NewFromInt(maxUnidadesItem)) {
		return 0, msgUnidadesDemais
	}
	return int(q.RoundUp(0).IntPart()), ""
}

// volumesDe monta as caixas da cotação: a caixa informada à mão ou um volume por produto, com peso e medidas do cadastro.
func volumesDe(ctx context.Context, tx pgx.Tx, in FreteCotarIn, declarado decimal.Decimal) ([]Volume, []string, error) {
	if p := in.Pacote; p != nil {
		var v Volume
		campos := map[string]string{}
		for _, c := range []struct {
			chave, valor string
			dst          *decimal.Decimal
		}{{"pacote.peso_kg", p.PesoKg, &v.PesoKg}, {"pacote.largura_cm", p.LarguraCm, &v.LarguraCm}, {"pacote.altura_cm", p.AlturaCm, &v.AlturaCm}, {"pacote.comprimento_cm", p.ComprimentoCm, &v.ComprimentoCm}} {
			d, ok := positivo(c.valor)
			if !ok {
				campos[c.chave] = "Informe um número maior que zero."
			}
			*c.dst = d
		}
		if len(campos) > 0 {
			return nil, nil, apperr.Invalid(campos)
		}
		v.Quantidade, v.Seguro = 1, declarado
		return []Volume{v}, nil, nil
	}
	if len(in.Itens) == 0 {
		return nil, nil, apperr.InvalidMsg("Informe os produtos do pedido ou o peso e as medidas da caixa.")
	}
	var vols []Volume
	var faltam []string
	unidades := 0
	for i, it := range in.Itens {
		n, msg := unidadesDe(it.Quantidade)
		if msg != "" {
			return nil, nil, apperr.Invalid(map[string]string{fmt.Sprintf("itens.%d.quantidade", i): msg})
		}
		var nome string
		var peso, larg, alt, comp decimal.Decimal
		err := tx.QueryRow(ctx, `SELECT nome, coalesce(peso_bruto, peso_liquido, 0), coalesce(largura, 0), coalesce(altura, 0), coalesce(comprimento, 0) FROM itens WHERE id = $1`, it.ItemID).Scan(&nome, &peso, &larg, &alt, &comp)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, apperr.Invalid(map[string]string{fmt.Sprintf("itens.%d.item_id", i): "Produto não encontrado."})
		}
		if err != nil {
			return nil, nil, err
		}
		if !peso.IsPositive() || !larg.IsPositive() || !alt.IsPositive() || !comp.IsPositive() {
			faltam = append(faltam, nome)
			continue
		}
		vols = append(vols, Volume{PesoKg: peso, LarguraCm: larg, AlturaCm: alt, ComprimentoCm: comp, Quantidade: n})
		unidades += n
	}
	if len(faltam) > 0 {
		return nil, nil, apperr.InvalidMsg("Faltam peso e medidas no cadastro de: " + strings.Join(faltam, ", ") + ". Cadastre-os no produto ou informe a caixa manualmente.")
	}
	ratearSeguro(vols, unidades, declarado)
	return vols, nil, nil
}

// ratearSeguro divide o valor declarado pelas unidades: o seguro vale por unidade em cada volume.
func ratearSeguro(vols []Volume, unidades int, declarado decimal.Decimal) {
	if !declarado.IsPositive() || unidades <= 0 {
		return
	}
	porUn := declarado.Div(decimal.NewFromInt(int64(unidades))).Round(2)
	for i := range vols {
		vols[i].Seguro = porUn
	}
}
