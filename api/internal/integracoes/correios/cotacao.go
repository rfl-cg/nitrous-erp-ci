package correios

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/frete"
	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
)

// Servico é um serviço dos Correios que a empresa quer cotar: o código do contrato (5 dígitos) e o nome para a tela.
type Servico struct {
	Codigo string `json:"codigo"`
	Nome   string `json:"nome"`
}

// ServicosPadrao: PAC e SEDEX do contrato com agência. Os códigos dos outros serviços do contrato a empresa informa na
// configuração da conexão (Central de integrações). (confirmar os códigos com o contrato de cada empresa)
var ServicosPadrao = []Servico{{"03298", "PAC"}, {"03220", "SEDEX"}}

const maxServicos = 10

var reCodigo = regexp.MustCompile(`^\d{5}$`)

// listaServicos é a leitura e a validação da lista de serviços, comuns a todos os provedores de frete (frete.ListaConfig).
var listaServicos = frete.ListaConfig{
	Chave: "servicos", Codigo: reCodigo, Max: maxServicos, Plural: "serviços",
	Padrao:       []frete.ItemConfig{{Codigo: "03298", Nome: "PAC"}, {Codigo: "03220", Nome: "SEDEX"}},
	MsgVazio:     "escolha ao menos um serviço dos Correios",
	MsgCodigo:    "o código do serviço tem 5 números (ex.: 03298)",
	NomeFallback: func(cod string) string { return "Serviço " + cod },
}

// ServicosDe lê os serviços da configuração da conexão (config.servicos); sem nenhum, os padrão.
func ServicosDe(cfg map[string]any) []Servico {
	var out []Servico
	for _, i := range listaServicos.Ler(cfg) {
		out = append(out, Servico{Codigo: i.Codigo, Nome: i.Nome})
	}
	return out
}

// ValidarConfig confere e normaliza a configuração que a Central guarda na conexão: {"servicos":[{"codigo","nome"}]}.
func (c *Conector) ValidarConfig(in map[string]any) (map[string]any, error) {
	return listaServicos.Validar(in)
}

// Limites dos objetos dos Correios (caixa/pacote), em cm e g. (confirmar contra o manual vigente do contrato)
const (
	pesoMaxG      = 30000
	ladoMaxCm     = 105
	somaMaxCm     = 200
	compMinCm     = 16
	largMinCm     = 11
	altMinCm      = 2
	maxObjetos    = 50 // cada unidade é um objeto cotado; passando disto a cotação pede a caixa à mão
	loteMaxPreco  = 100
	loteMaxPrazo  = 20
	rotaPreco     = "/preco/v1/nacional"
	rotaPrazo     = "/prazo/v1/nacional"
	transportador = "Correios"
)

type objeto struct {
	pesoG, comp, larg, alt int
	seguro                 decimal.Decimal
}

func cm(d decimal.Decimal, min int) int {
	v := int(d.Ceil().IntPart())
	if v < min {
		return min
	}
	return v
}

// objetosDe transforma os volumes (uma linha por produto, com quantidade) em objetos de postagem, um por unidade.
func objetosDe(vols []frete.Volume) ([]objeto, error) {
	var out []objeto
	for _, v := range vols {
		q := v.Quantidade
		if q < 1 {
			q = 1
		}
		g := int(math.Ceil(v.PesoKg.Mul(decimal.NewFromInt(1000)).InexactFloat64()))
		o := objeto{pesoG: g, comp: cm(v.ComprimentoCm, compMinCm), larg: cm(v.LarguraCm, largMinCm), alt: cm(v.AlturaCm, altMinCm), seguro: v.Seguro}
		for i := 0; i < q; i++ {
			out = append(out, o)
			if len(out) > maxObjetos {
				return nil, fmt.Errorf("%w: são volumes demais para cotar nos Correios; informe a caixa manualmente", frete.ErrDados)
			}
		}
	}
	return out, nil
}

// foraDoLimite explica por que um objeto não pode ser postado (vazio = pode).
func (o objeto) foraDoLimite() string {
	switch {
	case o.pesoG > pesoMaxG:
		return "Peso acima de 30 kg: os Correios não postam."
	case o.comp > ladoMaxCm || o.larg > ladoMaxCm || o.alt > ladoMaxCm:
		return "Medida acima de 105 cm: os Correios não postam."
	case o.comp+o.larg+o.alt > somaMaxCm:
		return "Comprimento + largura + altura acima de 200 cm: os Correios não postam."
	}
	return ""
}

type itemPreco struct {
	CoProduto    string `json:"coProduto"`
	NuRequisicao string `json:"nuRequisicao,omitempty"`
	PsObjeto     string `json:"psObjeto"`
	TpObjeto     string `json:"tpObjeto"`
	Comprimento  string `json:"comprimento"`
	Largura      string `json:"largura"`
	Altura       string `json:"altura"`
	CEPOrigem    string `json:"cepOrigem"`
	CEPDestino   string `json:"cepDestino"`
	VlDeclarado  string `json:"vlDeclarado,omitempty"`
	NuContrato   string `json:"nuContrato,omitempty"`
	NuDR         string `json:"nuDR,omitempty"`
}

type respPreco struct {
	CoProduto    string `json:"coProduto"`
	NuRequisicao string `json:"nuRequisicao"`
	PcFinal      moeda  `json:"pcFinal"`
	TxErro       string `json:"txErro"`
}

type itemPrazo struct {
	CoProduto    string `json:"coProduto"`
	NuRequisicao string `json:"nuRequisicao,omitempty"`
	CEPOrigem    string `json:"cepOrigem"`
	CEPDestino   string `json:"cepDestino"`
}

type respPrazo struct {
	CoProduto    string `json:"coProduto"`
	NuRequisicao string `json:"nuRequisicao"`
	Prazo        int    `json:"prazoEntrega"`
	TxErro       string `json:"txErro"`
}

var reCodigoErro = regexp.MustCompile(`^[A-Z]{2,4}-\d+:\s*`)

func limpaErro(s string) string {
	s = strings.TrimSpace(reCodigoErro.ReplaceAllString(strings.TrimSpace(s), ""))
	if s == "" {
		return "Serviço indisponível para este trecho."
	}
	s = texto.LimitarBytes(s, 200)
	return s
}

// Cotar devolve preço e prazo de cada serviço configurado. Vários volumes somam o preço (um objeto por unidade) e o prazo é o do
// serviço para o trecho. Um serviço que o trecho, as medidas ou o contrato não atendem volta com Erro, sem derrubar os outros.
func (c *Conector) Cotar(ctx context.Context, cred integracoes.Credenciais, ambiente string, servicos []Servico, p frete.Pedido) ([]frete.Opcao, error) {
	if err := faltaCampo(cred); err != nil {
		return nil, fmt.Errorf("%w: %s", frete.ErrCredencial, err.Error())
	}
	objs, err := objetosDe(p.Volumes)
	if err != nil {
		return nil, err
	}
	if len(objs) == 0 {
		return nil, fmt.Errorf("%w: sem volumes", frete.ErrDados)
	}
	out := make([]frete.Opcao, 0, len(servicos))
	erroDe := map[string]string{}
	for _, o := range objs {
		if m := o.foraDoLimite(); m != "" {
			for _, s := range servicos {
				erroDe[s.Codigo] = m
			}
			break
		}
	}
	contrato, dr := strings.TrimSpace(cred["contrato"]), strings.TrimSpace(cred["dr"])

	// preço: um item por serviço e objeto, em lotes de até 100
	var itens []itemPreco
	for si, s := range servicos {
		if erroDe[s.Codigo] != "" {
			continue
		}
		for oi, o := range objs {
			it := itemPreco{CoProduto: s.Codigo, NuRequisicao: fmt.Sprintf("%d-%d", si, oi), PsObjeto: fmt.Sprint(o.pesoG), TpObjeto: "2", Comprimento: fmt.Sprint(o.comp), Largura: fmt.Sprint(o.larg),
				Altura: fmt.Sprint(o.alt), CEPOrigem: p.CEPOrigem, CEPDestino: p.CEPDestino, NuContrato: contrato}
			if contrato != "" {
				it.NuDR = dr
			}
			if o.seguro.IsPositive() {
				it.VlDeclarado = br.VirgulaDe(o.seguro, 2)
			}
			itens = append(itens, it)
		}
	}
	soma := map[string]decimal.Decimal{}
	vistos := map[string]int{}
	for i := 0; i < len(itens); i += loteMaxPreco {
		fim := min(i+loteMaxPreco, len(itens))
		var rs []respPreco
		if err := c.chamar(ctx, cred, ambiente, rotaPreco, map[string]any{"idLote": "1", "parametrosProduto": itens[i:fim]}, &rs); err != nil {
			return nil, err
		}
		for _, r := range rs {
			if r.TxErro != "" {
				if erroDe[r.CoProduto] == "" {
					erroDe[r.CoProduto] = limpaErro(r.TxErro)
				}
				continue
			}
			soma[r.CoProduto] = soma[r.CoProduto].Add(r.PcFinal.Decimal)
			vistos[r.CoProduto]++
		}
	}

	// prazo: depende só do trecho; falha aqui não impede o preço (o serviço sai sem prazo)
	prazo := map[string]int{}
	var ps []itemPrazo
	for si, s := range servicos {
		if erroDe[s.Codigo] == "" {
			ps = append(ps, itemPrazo{CoProduto: s.Codigo, NuRequisicao: fmt.Sprint(si), CEPOrigem: p.CEPOrigem, CEPDestino: p.CEPDestino})
		}
	}
	for i := 0; i < len(ps); i += loteMaxPrazo {
		fim := min(i+loteMaxPrazo, len(ps))
		var rs []respPrazo
		err := c.chamar(ctx, cred, ambiente, rotaPrazo, map[string]any{"idLote": "1", "parametrosPrazo": ps[i:fim]}, &rs)
		var e *ErroAPI
		if errors.As(err, &e) && e.Credencial() {
			return nil, err
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		for _, r := range rs {
			if r.TxErro == "" && r.Prazo > 0 {
				prazo[r.CoProduto] = r.Prazo
			}
		}
	}

	for _, s := range servicos {
		o := frete.Opcao{ServicoID: s.Codigo, Servico: s.Nome, Transportadora: transportador}
		switch {
		case erroDe[s.Codigo] != "":
			o.Erro = erroDe[s.Codigo]
		case vistos[s.Codigo] < len(objs) || !soma[s.Codigo].IsPositive():
			o.Erro = "Serviço sem preço para este trecho."
		default:
			o.Preco = soma[s.Codigo].Round(2)
			o.PrazoMin, o.PrazoMax = prazo[s.Codigo], prazo[s.Codigo]
		}
		out = append(out, o)
	}
	return out, nil
}
