package httpapi

// O que o acesso de suporte (CD-17) nunca vê, aplicado num ponto só a toda resposta dele, por cima das classes sensíveis (PERM-17):
// endereços e credenciais (links públicos, tokens, Pix, linha digitável), dados pessoais em campos sem `sensivel`, texto livre,
// custo, margem e comissão. Não muda nada para as pessoas da empresa: não há etiqueta nova nos tipos.
// A conferência é pelo nome do campo no JSON e, como rede de segurança, pelo formato do valor.

import (
	"bytes"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
)

// TextoOcultoSuporte é o que aparece no lugar do texto livre.
const TextoOcultoSuporte = "Oculto no acesso de suporte"

var (
	// respostas que só dizem o que a pessoa pode fazer: os nomes das classes não são dados
	semLimpeza = conjunto("meus-campos-protegidos", "obter-meu-acesso", "meus-limites")
	// aqui «descricao» é texto digitado sobre pessoas e pagamentos, não o nome de um produto
	descricaoLivre = conjunto("listar-contas-a-pagar", "obter-conta-a-pagar", "listar-contas-a-receber", "obter-conta-a-receber",
		"listar-contas-fixas", "obter-conta-fixa", "listar-transferencias-contas", "fluxo-de-caixa", "resumo-financeiro", "conta-da-venda",
		"listar-devolucoes", "obter-devolucao", "obter-nfse", "listar-movimentacoes-estoque", "movimentacoes-produto", "listar-grupos-acesso")
	// digitado por alguém ou montado com valores do crédito: oculto pelo nome inteiro do campo
	chavesTexto = conjunto("aviso_venda", "aviso_limite", "aviso_cotacao", "proposta_condicoes", "proposta_capa_titulo", "motivo_cancelamento")
	// custo que o nome do campo sozinho não denuncia: componentes do custo, preço do fornecedor, entradas do estoque e o valor liberado
	chavesDeCompra = conjunto("despesas_acessorias", "outras_despesas", "valor_ref", "entradas.valor", "fornecedores.preco")
	// o «motivo» destas é a resposta da SEFAZ ou o do próprio acesso de suporte
	motivoVisivel = conjunto("listar-nfe", "obter-nfe", "conferir-nfe", "listar-nfce", "obter-nfce", "conferir-nfce", "listar-nfse", "obter-nfse",
		"divergencias-fiscais", "explicar-rejeicao-sefaz", "estado-homologacao", "obter-config-suporte", "gerar-relatorio")

	palavrasCredencial = conjunto("token", "link", "links", "url", "urls", "senha", "segredo", "secret", "csc", "qrcode", "qr", "pix", "brcode", "emv", "payload", "copia")
	chavesCredencial   = conjunto("linha_digitavel", "codigo_verificacao", "codigo_barras_boleto", "vale_codigo", "cupom_codigo", "venda_codigo_gerente")
	palavrasPessoa     = conjunto("cpf", "rg", "nascimento")
	palavrasContato    = conjunto("telefone", "telefones", "celular", "celular1", "celular2", "whatsapp", "fax", "email", "emails", "logradouro", "complemento", "cep", "bairro", "endereco", "ip", "ips", "agent", "navegador", "destinatario", "contato")
	palavrasTexto      = conjunto("observacao", "observacoes", "obs", "anotacao", "anotacoes", "comentario", "comentarios", "justificativa", "mensagem", "complementar", "complementares", "fisco", "instrucoes", "detalhes", "introducao", "informacoes", "revisao", "historico", "resposta", "correcao", "texto", "assunto")
	palavrasCusto      = conjunto("custo", "custos", "margem", "lucro", "markup", "comissao", "comissoes", "cmv")
	palavrasLugar      = conjunto("lat", "lon", "lng", "latitude", "longitude")

	reData     = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}([T ].*)?$`)
	reMes      = regexp.MustCompile(`^\d{4}-\d{2}$`)
	reUUID     = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	reEmail    = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	reCPF      = regexp.MustCompile(`\b\d{3}\.\d{3}\.\d{3}-\d{2}\b`)
	reOnze     = regexp.MustCompile(`\b\d{11}\b`)
	reTelefone = regexp.MustCompile(`\(\d{2}\)\s?9?\d{4}[- ]?\d{4}`)
	reEndereco = regexp.MustCompile(`(?i)/publico/|https?://\S+/(p|catalogo|pesquisa|lead|cotacao|pedido|d|portal|consentimento)/|^/(p|cotacao|pedido|catalogo)/|wa\.me/|[?&](token|assinatura|signature|sig)=`)
)

// LimparParaSuporte devolve o corpo da resposta como o acesso de suporte pode vê-lo (JSON genérico, números como vieram).
func LimparParaSuporte(operacao string, v any) (any, error) {
	if _, ok := v.([]byte); ok || v == nil || semLimpeza[operacao] {
		return v, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var doc any
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if err := d.Decode(&doc); err != nil {
		return nil, err
	}
	return limpador{operacao}.valor("", doc), nil
}

type limpador struct{ operacao string }

func (l limpador) valor(chave string, v any) any {
	switch x := v.(type) {
	case map[string]any:
		if chave == "campos_extras" {
			for k := range x {
				x[k] = TextoOcultoSuporte
			}
			return x
		}
		_, temCEP := x["cep"]
		_, temRua := x["logradouro"]
		for k, filho := range x {
			if k == "numero" && (temCEP || temRua) {
				if s, ok := filho.(string); ok && s != "" {
					x[k] = "••••"
					continue
				}
			}
			if chavesDeCompra[chave+"."+k] {
				x[k] = semValor(filho)
				continue
			}
			x[k] = l.valor(k, filho)
		}
		return x
	case []any:
		for i := range x {
			x[i] = l.valor(chave, x[i])
		}
		return x
	case string:
		return l.texto(chave, x)
	case json.Number:
		if chaveDeCusto(chave) {
			return json.Number("0")
		}
		if palavrasLugar[strings.ToLower(chave)] {
			return nil
		}
		if len(x) == 11 && br.ValidCPF(string(x)) {
			return json.Number("0")
		}
	}
	return v
}

// semValor apaga um valor mantendo o tipo que a tela espera.
func semValor(v any) any {
	switch v.(type) {
	case string:
		return ""
	case json.Number:
		return json.Number("0")
	}
	return nil
}

func palavras(chave string) []string { return strings.Split(strings.ToLower(chave), "_") }

func tem(chave string, grupo map[string]bool) bool {
	return slices.ContainsFunc(palavras(chave), func(p string) bool { return grupo[p] })
}

func chaveDeCusto(chave string) bool {
	return chavesDeCompra[chave] || tem(chave, palavrasCusto) && !strings.Contains(chave, "centro")
}

func (l limpador) texto(chave, s string) string {
	k := strings.ToLower(chave)
	// identificadores, datas e enumerações não são dados pessoais (e a tela precisa deles no formato)
	if s == "" || k == "id" || strings.HasSuffix(k, "_id") || strings.HasSuffix(k, "_ids") || strings.HasPrefix(k, "tipo_") || reUUID.MatchString(s) {
		return s
	}
	if strings.HasPrefix(s, "data:") && !strings.Contains(k, "logo") || reEndereco.MatchString(s) || chavesCredencial[k] || tem(k, palavrasCredencial) {
		return ""
	}
	if tem(k, palavrasPessoa) && !(reData.MatchString(s) && !strings.Contains(k, "nascimento")) {
		if m := acesso.Mascarar("cpf", s); m != s || strings.Contains(s, "•") {
			return m
		}
		return "••••" // RG e outros formatos que a máscara de CPF não reconhece
	}
	if reData.MatchString(s) {
		return s
	}
	if tem(k, palavrasTexto) || chavesTexto[k] || (k == "descricao" && descricaoLivre[l.operacao]) || (tem(k, conjuntoMotivo) && !motivoVisivel[l.operacao]) {
		return TextoOcultoSuporte
	}
	if chaveDeCusto(k) {
		return ""
	}
	if tem(k, conjuntoDoc) && len(br.Digits(s)) == 11 {
		return acesso.Mascarar("documento", s)
	}
	if (tem(k, palavrasContato) || k == "para") && !strings.Contains(s, "•") {
		switch {
		case strings.Contains(s, "@"):
			return texto.MascararEmail(s)
		case tem(k, palavrasTelefone):
			return acesso.Mascarar("telefone", s)
		}
		return "••••"
	}
	// rede de segurança: o formato do valor, qualquer que seja o nome do campo
	s = reEmail.ReplaceAllStringFunc(s, texto.MascararEmail)
	s = reCPF.ReplaceAllStringFunc(s, func(c string) string { return acesso.Mascarar("cpf", c) })
	s = reOnze.ReplaceAllStringFunc(s, func(c string) string {
		if br.ValidCPF(c) {
			return acesso.Mascarar("cpf", c)
		}
		return c
	})
	return reTelefone.ReplaceAllStringFunc(s, func(c string) string { return acesso.Mascarar("telefone", c) })
}

var (
	conjuntoMotivo   = conjunto("motivo")
	conjuntoDoc      = conjunto("documento", "doc", "cnpj")
	palavrasTelefone = conjunto("telefone", "telefones", "celular", "celular1", "celular2", "whatsapp", "fax")
)

// reDigitos casa uma sequência longa de dígitos, com a pontuação de CPF, CNPJ ou telefone.
var reDigitos = regexp.MustCompile(`\d[\d\s().+/-]{4,}\d`)

// filtrosOcultos procuram, por definição, num dado que o suporte não vê (mascarado ou texto oculto): valem recusa com qualquer
// valor, até um pedaço curto. Campos extras saem ocultos, então os filtros por eles também.
var filtrosOcultos = conjunto("documento", "cpf", "telefone", "celular", "email", "bairro", "descricao", "campo", "valor_extra", "campo_extra_valor")

// No acesso de suporte a consulta tem teto; o que passa dele é recusado sem olhar (negado por padrão).
const (
	consultaMaxBytes      = 8192
	consultaMaxParametros = 200
)

// consultaRecusada julga a consulta crua com o leitor estrito. O Huma lê os filtros por outro caminho, que aceita o que
// url.URL.Query() descarta calada (par com «;», escape inválido, consulta vazia com mais de 10 mil «&»): o que o leitor estrito
// não entende é recusado. Parâmetro sem «=» também (SUP-02): o leitor estrito o entende como vazio, mas o Huma o lê como «true»
// e busca essa palavra.
func consultaRecusada(crua string) bool {
	if len(crua) > consultaMaxBytes || strings.Count(crua, "&") >= consultaMaxParametros {
		return true
	}
	for par := range strings.SplitSeq(crua, "&") {
		if par != "" && !strings.Contains(par, "=") {
			return true
		}
	}
	consulta, err := url.ParseQuery(crua)
	return err != nil || buscaPessoal(consulta)
}

// buscaPessoal diz se a consulta procura por dado que o suporte não vê: o resultado confirmaria o valor que a máscara esconde.
//
// Regra da busca no acesso de suporte (SUP-01):
//  1. aqui: filtro de dado mascarado ou oculto (filtrosOcultos), texto com «@» ou com 6 dígitos ou mais é recusado;
//  2. a busca livre passa, mas só casa com nome, número e código (os serviços usam busca.NomeNoSuporte): pedaço de documento,
//     de e-mail ou de observação não acha ninguém.
func buscaPessoal(consulta map[string][]string) bool {
	for nome, valores := range consulta {
		for _, v := range valores {
			switch {
			case v == "":
			case filtrosOcultos[nome]:
				return true
			case reUUID.MatchString(v) || reData.MatchString(v) || reMes.MatchString(v):
			case strings.Contains(v, "@"):
				return true
			default:
				if m := reDigitos.FindString(v); len(br.Digits(m)) >= 6 {
					return true
				}
			}
		}
	}
	return false
}
