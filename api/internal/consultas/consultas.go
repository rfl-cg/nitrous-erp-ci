// Package consultas busca dados públicos de CNPJ e NCM (BrasilAPI) e CEP (ViaCEP) para preencher cadastros.
// As consultas passam pela API (nunca direto do navegador) e ficam em cache por 24 h.
package consultas

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/fiscal/tabelas"
	"nitrous/api/internal/ibge"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/texto"
)

type Empresa struct {
	CNAE         string `json:"cnae"`
	CNPJ         string `json:"cnpj"`
	RazaoSocial  string `json:"razao_social"`
	NomeFantasia string `json:"nome_fantasia"`
	Situacao     string `json:"situacao"`
	Email        string `json:"email"`
	Telefone     string `json:"telefone"`
	Endereco     CEP    `json:"endereco"`
}

type CEP struct {
	CEP         string `json:"cep"`
	Logradouro  string `json:"logradouro"`
	Numero      string `json:"numero,omitempty"`
	Complemento string `json:"complemento"`
	Bairro      string `json:"bairro"`
	Cidade      string `json:"cidade"`
	UF          string `json:"uf"`
	CodigoIBGE  string `json:"codigo_ibge,omitempty" doc:"Código IBGE do município (7 dígitos), quando a cidade é encontrada na tabela do IBGE"`
}

// PermConsulta: quem preenche cadastro por CNPJ ou CEP (clientes, fornecedores, transportadoras, funcionários, empresa, fiscal).
const PermConsulta = "cadastros.clientes.criar|cadastros.clientes.editar|cadastros.fornecedores.criar|cadastros.fornecedores.editar|" +
	"cadastros.transportadoras.criar|cadastros.transportadoras.editar|cadastros.funcionarios.criar|cadastros.funcionarios.editar|" +
	"config.empresa|fiscal.auxiliares.criar|fiscal.auxiliares.editar|" +
	// chave de API só de leitura (mcp:read) continua consultando pelo MCP
	"cadastros.clientes.ver|cadastros.fornecedores.ver|cadastros.transportadoras.ver"

const (
	cacheTeto = 5000
	cacheTTL  = 24 * time.Hour
	// limiteCorpo é o teto da resposta do serviço público de consulta (CNPJ, CEP, NCM): a maior legítima tem poucos KB.
	limiteCorpo = 1 << 20
)

type Service struct {
	fake   bool
	client *http.Client
	mu     sync.Mutex
	cache  map[string]*list.Element // LRU com teto e TTL: a chave (CEP/CNPJ) vem do usuário e não pode crescer sem fim
	ordem  *list.List
	lim    *limite.Limitador // consultas externas por usuário
	agora  func() time.Time
}

type cached struct {
	key string
	v   any
	exp time.Time
}

func New(fake bool) *Service {
	lim := limite.NovoLimitador(30, time.Minute)
	lim.Teto = 10000
	// redirect-ok: BrasilAPI e ViaCEP são públicos e sem credencial, e podem responder 3xx (barra final, balanceador) no uso normal
	return &Service{fake: fake, client: &http.Client{Timeout: 8 * time.Second}, cache: map[string]*list.Element{}, ordem: list.New(), lim: lim, agora: time.Now}
}

// autorizar exige permissão de cadastro e aplica o limite por usuário (a consulta sai pelo IP da plataforma).
// Vale para a API e para o MCP, que chamam o mesmo service.
func (s *Service) autorizar(ctx context.Context) error {
	if err := perms.Require(ctx, PermConsulta); err != nil {
		return err
	}
	p := authctx.Atual(ctx)
	chave := p.TenantID.String() + "|" + p.AtorID().String()
	if _, ok := s.lim.Permitir(chave); !ok {
		return apperr.TooManyRequests("Muitas consultas em pouco tempo. Aguarde um minuto ou preencha manualmente.", time.Minute)
	}
	return nil
}

func (s *Service) get(key string) (any, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	el, ok := s.cache[key]
	if !ok {
		return nil, false
	}
	c := el.Value.(*cached)
	if s.agora().After(c.exp) {
		s.ordem.Remove(el)
		delete(s.cache, key)
		return nil, false
	}
	s.ordem.MoveToFront(el)
	return c.v, true
}

func (s *Service) put(key string, v any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	exp := s.agora().Add(cacheTTL)
	if el, ok := s.cache[key]; ok {
		el.Value = &cached{key, v, exp}
		s.ordem.MoveToFront(el)
		return
	}
	s.cache[key] = s.ordem.PushFront(&cached{key, v, exp})
	for s.ordem.Len() > cacheTeto {
		last := s.ordem.Back()
		s.ordem.Remove(last)
		delete(s.cache, last.Value.(*cached).key)
	}
}

func (s *Service) fetch(ctx context.Context, url string, dst any) error {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	req.Header.Set("User-Agent", "NitrousERP/0.1")
	res, err := s.client.Do(req)
	if err != nil {
		return apperr.Conflict("O serviço de consulta não respondeu. Tente novamente ou preencha manualmente.")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusBadRequest {
		return apperr.NotFound("Cadastro")
	}
	if res.StatusCode != http.StatusOK {
		return apperr.Conflict("O serviço de consulta está indisponível agora. Preencha manualmente.")
	}
	err = rede.LerJSON(res.Body, limiteCorpo, dst)
	if errors.Is(err, rede.ErrCorpoGrande) {
		return apperr.Conflict("O serviço de consulta está indisponível agora. Preencha manualmente.")
	}
	return err
}

func (s *Service) CNPJ(ctx context.Context, cnpj string) (Empresa, error) {
	if err := s.autorizar(ctx); err != nil {
		return Empresa{}, err
	}
	d := br.DocCNPJ(cnpj)
	if !br.ValidCNPJ(cnpj) {
		return Empresa{}, apperr.Invalid(map[string]string{"cnpj": "CNPJ inválido."})
	}
	if v, ok := s.get("cnpj:" + d); ok {
		return v.(Empresa), nil
	}
	if s.fake {
		e := Empresa{CNPJ: d, RazaoSocial: "MERCADINHO BOM PRECO LTDA", NomeFantasia: "BOM PRECO", Situacao: "ATIVA", Email: "compras@bompreco.com.br", Telefone: "7532216181",
			Endereco: CEP{CEP: "44001000", Logradouro: "RUA DAS FLORES", Numero: "120", Bairro: "CENTRO", Cidade: "Feira de Santana", UF: "BA", CodigoIBGE: "2910800"}}
		return e, nil
	}
	var r struct {
		CNAE         int    `json:"cnae_fiscal"`
		RazaoSocial  string `json:"razao_social"`
		NomeFantasia string `json:"nome_fantasia"`
		Situacao     string `json:"descricao_situacao_cadastral"`
		Email        string `json:"email"`
		Tel          string `json:"ddd_telefone_1"`
		CEP          string `json:"cep"`
		TipoLog      string `json:"descricao_tipo_de_logradouro"`
		Logradouro   string `json:"logradouro"`
		Numero       string `json:"numero"`
		Complemento  string `json:"complemento"`
		Bairro       string `json:"bairro"`
		Municipio    string `json:"municipio"`
		UF           string `json:"uf"`
	}
	if err := s.fetch(ctx, "https://brasilapi.com.br/api/cnpj/v1/"+d, &r); err != nil {
		if e, ok := apperr.As(err); ok && e.Kind == apperr.KindNotFound && !br.SoDigitos(d) {
			return Empresa{}, apperr.Conflict("A consulta automática não encontrou este CNPJ alfanumérico (a base da Receita ainda pode não ter o cadastro). Preencha os dados manualmente.")
		}
		return Empresa{}, err
	}
	cnae := ""
	if r.CNAE > 0 {
		cnae = fmt.Sprintf("%07d", r.CNAE)
	}
	e := Empresa{CNAE: cnae, CNPJ: d, RazaoSocial: r.RazaoSocial, NomeFantasia: r.NomeFantasia, Situacao: r.Situacao, Email: strings.ToLower(r.Email), Telefone: br.Digits(r.Tel),
		Endereco: CEP{CEP: br.Digits(r.CEP), Logradouro: strings.TrimSpace(r.TipoLog + " " + r.Logradouro), Numero: r.Numero, Complemento: r.Complemento,
			Bairro: r.Bairro, Cidade: titulo(r.Municipio), UF: r.UF, CodigoIBGE: ibge.Preencher(r.UF, r.Municipio)}}
	s.put("cnpj:"+d, e)
	return e, nil
}

func (s *Service) CEP(ctx context.Context, cep string) (CEP, error) {
	if err := s.autorizar(ctx); err != nil {
		return CEP{}, err
	}
	d := br.Digits(cep)
	if len(d) != 8 {
		return CEP{}, apperr.Invalid(map[string]string{"cep": "CEP deve ter 8 números."})
	}
	if v, ok := s.get("cep:" + d); ok {
		return v.(CEP), nil
	}
	if s.fake {
		return CEP{CEP: d, Logradouro: "Avenida Getúlio Vargas", Bairro: "Centro", Cidade: "Feira de Santana", UF: "BA", CodigoIBGE: "2910800"}, nil
	}
	var r struct {
		Logradouro  string `json:"logradouro"`
		Complemento string `json:"complemento"`
		Bairro      string `json:"bairro"`
		Localidade  string `json:"localidade"`
		UF          string `json:"uf"`
		Erro        any    `json:"erro"`
	}
	if err := s.fetch(ctx, fmt.Sprintf("https://viacep.com.br/ws/%s/json/", d), &r); err != nil {
		return CEP{}, err
	}
	if r.Erro != nil {
		return CEP{}, apperr.NotFound("CEP")
	}
	c := CEP{CEP: d, Logradouro: r.Logradouro, Complemento: r.Complemento, Bairro: r.Bairro, Cidade: r.Localidade, UF: r.UF, CodigoIBGE: ibge.Preencher(r.UF, r.Localidade)}
	s.put("cep:"+d, c)
	return c, nil
}

type NCM struct {
	Codigo    string `json:"codigo" doc:"8 números"`
	Descricao string `json:"descricao"`
}

var ncmFake = []NCM{
	{"22021000", "Águas, incluindo as águas minerais e as águas gaseificadas, adicionadas de açúcar ou de outros edulcorantes ou aromatizadas"},
	{"22011000", "Águas minerais e águas gaseificadas"},
	{"33051000", "Xampus"},
	{"19053100", "Bolachas e biscoitos adicionados de edulcorante"},
	{"04012010", "Leite UHT (Ultra High Temperature)"},
}

// NCM busca códigos NCM pelo número ou pela descrição (BrasilAPI). Devolve no máximo 30.
func (s *Service) NCM(ctx context.Context, q string) ([]NCM, error) {
	if _, err := perms.Principal(ctx); err != nil {
		return nil, err
	}
	q = strings.TrimSpace(q)
	if len([]rune(q)) < 2 {
		return []NCM{}, nil
	}
	key := "ncm:" + strings.ToLower(q)
	if v, ok := s.get(key); ok {
		return v.([]NCM), nil
	}
	if s.fake {
		out := []NCM{}
		n := br.Normalize(q)
		for _, x := range ncmFake {
			if strings.HasPrefix(x.Codigo, br.Digits(q)) && br.Digits(q) != "" || strings.Contains(br.Normalize(x.Descricao), n) {
				out = append(out, x)
			}
		}
		return out, nil
	}
	var r []struct {
		Codigo    string `json:"codigo"`
		Descricao string `json:"descricao"`
	}
	if err := s.fetch(ctx, "https://brasilapi.com.br/api/ncm/v1?search="+url.QueryEscape(q), &r); err != nil {
		return nil, err
	}
	out := []NCM{}
	for _, x := range r {
		c := br.Digits(x.Codigo)
		if len(c) != 8 { // só códigos completos servem para o cadastro
			continue
		}
		out = append(out, NCM{Codigo: c, Descricao: strings.TrimLeft(x.Descricao, "- ")})
		if len(out) == 30 {
			break
		}
	}
	s.put(key, out)
	return out, nil
}

// titulo é o título de nome: palavra de até 2 letras fica em minúscula, menos a primeira; espaços repetidos viram um.
// DUP-82: a mesma regra de tituloNome (apps/web/src/lib/consulta-cnpj-mapa.ts), provada pela tabela testdata/titulo.json.
// Conta letras (runas), não bytes: «às» fica em minúscula como no web.
func titulo(s string) string {
	words := strings.Fields(strings.ToLower(s))
	for i, w := range words {
		if utf8.RuneCountInString(w) > 2 || i == 0 {
			words[i] = texto.Capitalizar(w)
		}
	}
	return strings.Join(words, " ")
}

// CFOP busca na tabela oficial embutida (Portal da NF-e), pelo começo do código ou pela descrição.
func (s *Service) CFOP(q string, f tabelas.FiltroCFOP, limite int) []tabelas.CFOP {
	return tabelas.BuscarCFOP(q, f, limite)
}

// CEST lista os códigos do Convênio ICMS 142/18: os do NCM (inteiro ou só o começo) ou, com termo, a tabela toda com os do NCM
// primeiro (tabelas.BuscarCEST).
func (s *Service) CEST(ncm, q string, limite int) ([]tabelas.CEST, error) {
	limpo := strings.ReplaceAll(strings.TrimSpace(ncm), ".", "")
	if len(limpo) > 8 || limpo != "" && !br.SoDigitos(limpo) {
		return nil, apperr.Invalid(map[string]string{"ncm": "O NCM tem só números, até 8 dígitos."})
	}
	return tabelas.BuscarCEST(limpo, q, limite), nil
}

// Municipios busca municípios do IBGE pelo nome (sem acento nem caixa), da tabela embutida no binário. Dado público e igual
// para todas as empresas: não consulta serviço externo nem o banco.
func (s *Service) Municipios(uf, q string, limite int) []ibge.Municipio {
	return ibge.Pesquisar(uf, q, limite)
}

func (s *Service) Register(api huma.API) {
	tag := []string{"Consultas"}
	huma.Register(api, huma.Operation{OperationID: "consultar-municipios", Method: http.MethodGet, Path: "/consultas/municipios", Summary: "Buscar municípios do IBGE pelo nome (autocompletar da cidade)", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			UF     string `query:"uf" required:"false" doc:"Sigla do estado; filtra os municípios dele"`
			Q      string `query:"q" required:"false" doc:"Parte do nome, sem acento nem caixa. Vazio com UF lista os primeiros do estado"`
			Limite int    `query:"limite" required:"false" minimum:"0" maximum:"200" doc:"Quantos devolver (padrão 20)"`
		}) (*struct{ Body []ibge.Municipio }, error) {
			return &struct{ Body []ibge.Municipio }{s.Municipios(in.UF, in.Q, in.Limite)}, nil
		})
	huma.Register(api, huma.Operation{OperationID: "consultar-cfop", Method: http.MethodGet, Path: "/consultas/cfop", Summary: "Buscar CFOP pelo código ou descrição (tabela do Portal da NF-e)", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			Q          string `query:"q" required:"false" maxLength:"100" doc:"Começo do código ou palavras da descrição"`
			Direcao    string `query:"direcao" required:"false" enum:"entrada,saida" doc:"Entrada (1, 2, 3) ou saída (5, 6, 7)"`
			Transporte bool   `query:"transporte" required:"false" doc:"Só os CFOP de prestação de transporte (retenção do ICMS do transporte)"`
			NFe        bool   `query:"nfe" required:"false" doc:"Só os que podem ser usados em NF-e"`
			Limite     int    `query:"limite" required:"false" minimum:"0" maximum:"100" doc:"Quantos devolver (padrão 20)"`
		}) (*struct{ Body []tabelas.CFOP }, error) {
			return &struct{ Body []tabelas.CFOP }{s.CFOP(in.Q, tabelas.FiltroCFOP{Direcao: in.Direcao, Transporte: in.Transporte, NFe: in.NFe}, in.Limite)}, nil
		})
	huma.Register(api, huma.Operation{OperationID: "consultar-cest", Method: http.MethodGet, Path: "/consultas/cest", Summary: "Buscar CEST pelo NCM (Convênio ICMS 142/18)", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			NCM    string `query:"ncm" required:"false" maxLength:"10" doc:"NCM do produto, inteiro ou só o começo"`
			Q      string `query:"q" required:"false" maxLength:"100" doc:"Começo do código ou palavras da descrição"`
			Limite int    `query:"limite" required:"false" minimum:"0" maximum:"100" doc:"Quantos devolver (padrão 20)"`
		}) (*struct{ Body []tabelas.CEST }, error) {
			l, err := s.CEST(in.NCM, in.Q, in.Limite)
			return &struct{ Body []tabelas.CEST }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "consultar-cnpj", Method: http.MethodGet, Path: "/consultas/cnpj/{cnpj}", Summary: "Consultar dados públicos de um CNPJ", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			CNPJ string `path:"cnpj"`
		}) (*struct{ Body Empresa }, error) {
			e, err := s.CNPJ(ctx, in.CNPJ)
			return &struct{ Body Empresa }{e}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "consultar-cep", Method: http.MethodGet, Path: "/consultas/cep/{cep}", Summary: "Consultar endereço de um CEP", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			CEP string `path:"cep"`
		}) (*struct{ Body CEP }, error) {
			c, err := s.CEP(ctx, in.CEP)
			return &struct{ Body CEP }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "consultar-ncm", Method: http.MethodGet, Path: "/consultas/ncm", Summary: "Buscar NCM pelo código ou descrição", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			Q string `query:"q" doc:"Código (início) ou parte da descrição"`
		}) (*struct{ Body []NCM }, error) {
			l, err := s.NCM(ctx, in.Q)
			return &struct{ Body []NCM }{l}, httpapi.Err(ctx, err)
		})
}
