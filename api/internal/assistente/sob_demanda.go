package assistente

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"unicode"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
)

// IA-V2-01: ferramentas sob demanda. Em vez de enviar todas as centenas de consultas de leitura do MCP em cada pergunta,
// o Assistente envia um conjunto núcleo pequeno (≤ MaxNucleoFerramentas) escolhido pelo contexto da tela/módulo e deixa o
// restante sob demanda: na Anthropic usa busca nativa (defer_loading + tool_search_tool_bm25); na DeepSeek (e demais
// provedores) usa buscar_ferramentas sobre o catálogo PERM-35 filtrado pelo PerfilIA (PERM-36) e pelas permissões da pessoa.

const (
	// MaxNucleoFerramentas limita o conjunto núcleo de leitura enviado de início (critério IA-V2-01: ≤ 15 ferramentas).
	MaxNucleoFerramentas = 12
	// NomeBuscaFerramentas é o nome da ferramenta de descoberta usada fora da Anthropic.
	NomeBuscaFerramentas = "buscar_ferramentas"
	maxResultadosBusca   = 8

	// InstrucaoSobDemanda orienta o modelo a procurar consultas fora do núcleo (só entra quando buscar_ferramentas é oferecida).
	InstrucaoSobDemanda = "\nNem todas as consultas do ERP vêm carregadas de início. Se a consulta necessária não estiver entre as ferramentas disponíveis, chame buscar_ferramentas (por assunto ou módulo) antes de dizer que não consegue consultar."
)

// nucleoUniversal são as consultas mais frequentes no varejo (cobrem vendas, estoque, receber, pagar, financeiro, orçamentos e clientes).
var nucleoUniversal = []string{
	"buscar_clientes",
	"buscar_produtos",
	"listar_vendas",
	"listar_orcamentos_para_retomar",
	"listar_contas_a_receber",
	"listar_contas_a_pagar",
	"resumo_financeiro",
}

// nucleoGeral completa o núcleo quando a pessoa está na tela inicial ou sem contexto de módulo.
var nucleoGeral = []string{
	"painel_inicial",
	"agenda_de_hoje",
	"listar_orcamentos",
	"listar_compras",
	"ver_cliente",
}

// nucleoPorModulo prioriza as principais consultas do módulo da tela em que a pessoa está.
var nucleoPorModulo = map[acesso.ModuloIA][]string{
	acesso.IACadastros:  {"buscar_clientes", "ver_cliente", "buscar_fornecedores", "ver_fornecedor", "listar_funcionarios", "buscar_transportadoras"},
	acesso.IAItens:      {"buscar_produtos", "ver_produto", "buscar_servicos", "buscar_item_por_codigo", "listar_grupos_produtos", "listar_tabelas_preco"},
	acesso.IAEstoque:    {"listar_compras", "ver_compra", "listar_ajustes_estoque", "listar_transferencias", "sugestao_reposicao"},
	acesso.IAVendas:     {"listar_vendas", "ver_venda", "listar_orcamentos", "ver_orcamento", "listar_devolucoes", "listar_entregas", "listar_orcamentos_para_retomar"},
	acesso.IAFinanceiro: {"resumo_financeiro", "listar_contas_a_receber", "listar_contas_a_pagar", "ver_lancamento", "consultar_fluxo_de_caixa", "consultar_dre", "listar_contas_bancarias", "aging_financeiro"},
	acesso.IAFiscal:     {"listar_notas_fiscais", "ver_nota_fiscal", "listar_notas_servico", "listar_notas_compras", "listar_obrigacoes_fiscais"},
	acesso.IARelatorios: {"consultar_painel", "painel_inicial", "listar_relatorios", "gerar_relatorio", "conta_da_venda"},
	acesso.IACRM:        {"agenda_de_hoje", "listar_agenda", "listar_oportunidades", "ver_cliente_360", "clientes_em_risco"},
	acesso.IAMarketing:  {"listar_campanhas_marketing", "listar_promocoes", "listar_cupons", "saldo_fidelidade", "consultar_roi"},
	acesso.IACanais:     {"listar_contas_canais", "listar_pedidos_canais", "listar_anuncios_canais", "listar_perguntas_canais", "resumo_repasses_canais"},
	acesso.IASistema:    {"listar_lojas", "listar_equipes", "ver_plano_da_empresa", "ia_uso", "listar_notificacoes"},
	acesso.IANucleo:     {"meu_perfil_ia", "explicar_meu_acesso", "meus_limites", "meus_campos_protegidos", "simular_acesso"},
}

// prefixosRotaModulo mapeia os prefixos de rota da web (apps/web/src/shell/modules.ts) para o módulo de IA do catálogo PERM-35.
// Prefixos mais específicos vêm antes dos genéricos.
var prefixosRotaModulo = []struct {
	prefixo string
	modulo  acesso.ModuloIA
}{
	{"/vendas/rotas-visita", acesso.IACRM},
	{"/vendas/crm-campo", acesso.IACRM},
	{"/cadastros/prospeccao", acesso.IACRM},
	{"/cadastros/carteira", acesso.IACRM},
	{"/configuracoes/integracoes", acesso.IACanais},
	{"/agenda", acesso.IACRM},
	{"/vendas", acesso.IAVendas},
	{"/orcamentos", acesso.IAVendas},
	{"/financeiro", acesso.IAFinanceiro},
	{"/estoque", acesso.IAEstoque},
	{"/itens", acesso.IAItens},
	{"/cadastros", acesso.IACadastros},
	{"/fiscal", acesso.IAFiscal},
	{"/relatorios", acesso.IARelatorios},
	{"/marketing", acesso.IAMarketing},
	{"/canais", acesso.IACanais},
	{"/configuracoes", acesso.IASistema},
	{"/plano", acesso.IASistema},
	{"/minha-conta", acesso.IASistema},
}

// ModuloDaRota identifica o módulo de IA correspondente à rota da tela (vazio para a tela inicial ou rota desconhecida).
func ModuloDaRota(rota string) acesso.ModuloIA {
	r := strings.ToLower(strings.TrimSpace(rota))
	if r == "" || r == "/" {
		return ""
	}
	for _, p := range prefixosRotaModulo {
		if r == p.prefixo || strings.HasPrefix(r, p.prefixo+"/") || strings.HasPrefix(r, p.prefixo+"?") {
			return p.modulo
		}
	}
	return ""
}

// NucleoCurado devolve cópias das listas curadas de ferramentas do núcleo (universal, geral e por módulo)
// para conferência contra o catálogo real do MCP e PERM-35.
func NucleoCurado() (universal, geral []string, porModulo map[acesso.ModuloIA][]string) {
	porModulo = make(map[acesso.ModuloIA][]string, len(nucleoPorModulo))
	for m, nomes := range nucleoPorModulo {
		porModulo[m] = slices.Clone(nomes)
	}
	return slices.Clone(nucleoUniversal), slices.Clone(nucleoGeral), porModulo
}

// filtrarLeituraPermitida remove qualquer ferramenta de leitura fora do PerfilIA (PERM-36).
// Em ModoAtivo, ExigirFerramentaIA já aplica PodeAcao(e.Acao); em ModoCompat/ModoSombra ela retorna nil.
// Quando exigirAcao é true (sob_demanda ligado), o filtro também aplica PodeAcao nesses modos para que
// buscar_ferramentas e defer_loading nunca exponham ferramenta sem permissão do usuário (com sob_demanda
// desligado, o comportamento em ModoCompat/ModoSombra permanece idêntico ao anterior).
func filtrarLeituraPermitida(ctx context.Context, leitura []ai.ToolDef, exigirAcao bool) []ai.ToolDef {
	_, logado := authctx.From(ctx)
	out := make([]ai.ToolDef, 0, len(leitura))
	for _, t := range leitura {
		if acesso.ExigirFerramentaIA(ctx, acesso.IATipoFerramenta, t.Tool.Name) != nil {
			continue
		}
		if exigirAcao && logado {
			if e, ok := acesso.EntradaDaIA(acesso.IATipoFerramenta, t.Tool.Name); ok && !acesso.PodeAcao(ctx, e.Acao) {
				continue
			}
		}
		out = append(out, t)
	}
	return out
}

// SelecionarNucleo separa as ferramentas de leitura já permitidas em núcleo (≤ MaxNucleoFerramentas) e adiadas, em ordem estável por nome.
func SelecionarNucleo(leitura []ai.ToolDef, ctxTela *IAContexto) (nucleo, adiadas []ai.ToolDef) {
	if len(leitura) <= MaxNucleoFerramentas {
		nucleo = slices.Clone(leitura)
		ordenarToolDefs(nucleo)
		return nucleo, nil
	}
	porNome := make(map[string]ai.ToolDef, len(leitura))
	for _, t := range leitura {
		porNome[t.Name] = t
	}
	escolhidas := make(map[string]bool, MaxNucleoFerramentas)
	adicionar := func(nome string) {
		if len(nucleo) >= MaxNucleoFerramentas || escolhidas[nome] {
			return
		}
		if t, ok := porNome[nome]; ok {
			escolhidas[nome] = true
			nucleo = append(nucleo, t)
		}
	}
	var mod acesso.ModuloIA
	if ctxTela != nil {
		mod = ModuloDaRota(ctxTela.Rota)
	}
	// 1) Ferramentas do módulo da tela atual (até 5, reservando espaço para o núcleo universal).
	const cotaModulo = 5
	if mod != "" {
		n := 0
		for _, nome := range nucleoPorModulo[mod] {
			if n >= cotaModulo {
				break
			}
			antes := len(nucleo)
			adicionar(nome)
			if len(nucleo) > antes {
				n++
			}
		}
	}
	// 2) Núcleo universal (as consultas mais comuns em qualquer tela).
	for _, nome := range nucleoUniversal {
		adicionar(nome)
	}
	// 3) Completa o que couber com o restante do módulo da tela ou com o conjunto geral.
	if mod != "" {
		for _, nome := range nucleoPorModulo[mod] {
			adicionar(nome)
		}
	} else {
		for _, nome := range nucleoGeral {
			adicionar(nome)
		}
	}
	// 4) Perfil restrito: se ainda sobrar vaga no núcleo, completa com curadas dos módulos presentes e depois em ordem alfabética.
	if len(nucleo) < MaxNucleoFerramentas {
		if mod != "" {
			for _, t := range leituraOrdenada(leitura) {
				if e, ok := acesso.EntradaDaIA(acesso.IATipoFerramenta, t.Name); ok && e.Modulo == mod {
					adicionar(t.Name)
				}
			}
		}
		for _, m := range acesso.ModulosIA() {
			for _, nome := range nucleoPorModulo[m.Chave] {
				adicionar(nome)
			}
		}
		for _, t := range leituraOrdenada(leitura) {
			adicionar(t.Name)
		}
	}
	for _, t := range leitura {
		if !escolhidas[t.Name] {
			adiadas = append(adiadas, t)
		}
	}
	ordenarToolDefs(nucleo)
	ordenarToolDefs(adiadas)
	return nucleo, adiadas
}

// PrepararFerramentasSobDemanda monta as ferramentas de leitura para a conversa com IA-V2-01 ligado:
// - na Anthropic, envia o núcleo sem defer_loading e as demais permitidas com DeferLoading=true (busca nativa);
// - na DeepSeek e demais provedores, envia só o núcleo e, havendo adiadas, acrescenta buscar_ferramentas.
func PrepararFerramentasSobDemanda(leitura []ai.ToolDef, ctxTela *IAContexto, provedor string) (tools []ai.ToolDef, buscaLocal bool) {
	nucleo, adiadas := SelecionarNucleo(leitura, ctxTela)
	if len(adiadas) == 0 {
		return nucleo, false
	}
	if provedor == ai.ProvedorAnthropic {
		out := make([]ai.ToolDef, 0, len(nucleo)+len(adiadas))
		for _, t := range nucleo {
			t.DeferLoading = false
			out = append(out, t)
		}
		for _, t := range adiadas {
			t.DeferLoading = true
			out = append(out, t)
		}
		return out, false
	}
	permitidas := leituraOrdenada(leitura)
	out := make([]ai.ToolDef, 0, len(nucleo)+1)
	out = append(out, nucleo...)
	out = append(out, NovaFerramentaBusca(permitidas))
	return out, true
}

type buscaFerramentaArgs struct {
	Consulta string `json:"consulta"`
	Modulo   string `json:"modulo"`
}

type buscaFerramentaItem struct {
	Nome      string `json:"nome"`
	Modulo    string `json:"modulo,omitempty"`
	Descricao string `json:"descricao"`
}

type buscaFerramentaSaida struct {
	Encontradas []buscaFerramentaItem `json:"encontradas"`
	Total       int                   `json:"total"`
	Mais        int                   `json:"mais,omitempty"`
	Modulos     []string              `json:"modulos,omitempty"`
	Aviso       string                `json:"aviso,omitempty"`
}

var esquemaBuscaFerramentas = json.RawMessage(`{"type":"object","properties":{"consulta":{"type":"string","description":"Palavras-chave em português sobre o que você quer consultar (ex.: 'nota fiscal', 'boleto', 'comissão', 'fluxo de caixa', 'estoque lote')."},"modulo":{"type":"string","description":"Opcional: filtra por módulo do ERP (cadastros, itens, estoque, vendas, financeiro, fiscal, relatorios, crm, marketing, canais, sistema, nucleo)."}}}`)

// NovaFerramentaBusca cria a ferramenta buscar_ferramentas fechada sobre o conjunto já filtrado de ferramentas permitidas.
// Como o fechamento só conhece ferramentas permitidas, nunca descobre nem ativa ferramenta proibida pelo PerfilIA ou por permissão.
func NovaFerramentaBusca(permitidas []ai.ToolDef) ai.ToolDef {
	pool := leituraOrdenada(permitidas)
	return ai.ToolDef{
		Tool: ai.Tool{
			Name:        NomeBuscaFerramentas,
			Description: "Procura consultas de leitura do ERP liberadas para esta pessoa pelo assunto ou módulo e as disponibiliza para uso na próxima etapa.",
			Schema:      esquemaBuscaFerramentas,
		},
		ReadOnly: false, // ferramenta de descoberta: não consome o limite de 3 leituras de negócio nem registra números
		Run: func(_ context.Context, raw json.RawMessage) (any, error) {
			var a buscaFerramentaArgs
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &a); err != nil {
					return nil, err
				}
			}
			consulta := strings.TrimSpace(a.Consulta)
			modulo := strings.TrimSpace(a.Modulo)
			if consulta == "" && modulo == "" {
				mods := modulosDisponiveis(pool)
				return ai.ResultadoDescoberta{Saida: buscaFerramentaSaida{
					Encontradas: []buscaFerramentaItem{},
					Modulos:     mods,
					Aviso:       "Informe consulta ou modulo para buscar ferramentas liberadas.",
				}}, nil
			}
			encontradas, total := buscarNoCatalogo(pool, consulta, modulo, maxResultadosBusca)
			itens := make([]buscaFerramentaItem, 0, len(encontradas))
			for _, t := range encontradas {
				mod := ""
				if e, ok := acesso.EntradaDaIA(acesso.IATipoFerramenta, t.Name); ok {
					mod = string(e.Modulo)
				}
				itens = append(itens, buscaFerramentaItem{Nome: t.Name, Modulo: mod, Descricao: texto.Limitar(t.Description, 180)})
			}
			saida := buscaFerramentaSaida{Encontradas: itens, Total: total}
			if total > len(encontradas) {
				saida.Mais = total - len(encontradas)
			}
			if len(itens) == 0 {
				saida.Aviso = "Nenhuma ferramenta liberada encontrada para essa busca."
			} else {
				saida.Aviso = "As ferramentas encontradas já estão liberadas para chamada na próxima rodada."
			}
			return ai.ResultadoDescoberta{Saida: saida, Ferramentas: encontradas}, nil
		},
	}
}

// BuscarNoCatalogo procura ferramentas dentro de permitidas por consulta textual (sem acento, pt-BR) e/ou módulo do catálogo PERM-35.
func BuscarNoCatalogo(permitidas []ai.ToolDef, consulta, modulo string, limite int) []ai.ToolDef {
	encontradas, _ := buscarNoCatalogo(permitidas, consulta, modulo, limite)
	return encontradas
}

func buscarNoCatalogo(permitidas []ai.ToolDef, consulta, modulo string, limite int) ([]ai.ToolDef, int) {
	if limite <= 0 {
		limite = maxResultadosBusca
	}
	modFiltro := normalizarModulo(modulo)
	consultaNorm := normalizarTextoBusca(consulta)
	termos := extrairTermosBusca(consultaNorm)
	nomeModulo := mapaNomesModulos()

	type candidato struct {
		t      ai.ToolDef
		pontos int
	}
	var lista []candidato
	for _, t := range permitidas {
		var modChave, modRotulo string
		if e, ok := acesso.EntradaDaIA(acesso.IATipoFerramenta, t.Name); ok {
			modChave = string(e.Modulo)
			modRotulo = nomeModulo[e.Modulo]
		}
		if modFiltro != "" && modChave != modFiltro {
			continue
		}
		if len(termos) == 0 {
			if modFiltro != "" {
				lista = append(lista, candidato{t: t, pontos: 1})
			}
			continue
		}
		pontos := pontuarFerramenta(t, modChave, modRotulo, consultaNorm, termos)
		if pontos > 0 {
			lista = append(lista, candidato{t: t, pontos: pontos})
		}
	}
	slices.SortFunc(lista, func(a, b candidato) int {
		if a.pontos != b.pontos {
			return b.pontos - a.pontos
		}
		return strings.Compare(a.t.Name, b.t.Name)
	})
	total := len(lista)
	if len(lista) > limite {
		lista = lista[:limite]
	}
	out := make([]ai.ToolDef, len(lista))
	for i, c := range lista {
		out[i] = c.t
	}
	return out, total
}

func pontuarFerramenta(t ai.ToolDef, modChave, modRotulo, consultaNorm string, termos []string) int {
	nomeNorm := normalizarTextoBusca(t.Name)
	if consultaNorm == nomeNorm || strings.ReplaceAll(consultaNorm, " ", "_") == strings.ToLower(t.Name) {
		return 1000
	}
	nomeToks := dividirAlfaNum(nomeNorm)
	descNorm := normalizarTextoBusca(t.Description)
	modNorm := modChave + " " + modRotulo

	pontos := 0
	casados := 0
	for _, q := range termos {
		raiz := raizPT(q)
		p := 0
		for _, nt := range nomeToks {
			rnt := raizPT(nt)
			if nt == q || rnt == raiz {
				p = max(p, 20)
			} else if strings.HasPrefix(nt, raiz) || (len(nt) >= 4 && strings.HasPrefix(q, rnt)) {
				p = max(p, 14)
			}
		}
		if p == 0 && strings.Contains(nomeNorm, raiz) {
			p = 10
		}
		if modChave == q || (modNorm != " " && strings.Contains(modNorm, raiz)) {
			p += 8
		}
		if strings.Contains(descNorm, q) {
			p += 6
		} else if raiz != q && strings.Contains(descNorm, raiz) {
			p += 4
		}
		if p > 0 {
			casados++
			pontos += p
		}
	}
	if casados == 0 {
		return 0
	}
	if casados == len(termos) {
		pontos += 30
	}
	return pontos
}

var palavrasVazias = map[string]bool{
	"a": true, "as": true, "o": true, "os": true, "e": true, "ou": true,
	"de": true, "da": true, "do": true, "das": true, "dos": true,
	"em": true, "no": true, "na": true, "nos": true, "nas": true,
	"para": true, "por": true, "com": true, "sem": true,
	"um": true, "uma": true, "uns": true, "umas": true, "que": true,
}

func normalizarTextoBusca(s string) string {
	return strings.TrimSpace(br.SemAcento(strings.ToLower(s)))
}

func dividirAlfaNum(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

func extrairTermosBusca(norm string) []string {
	brutos := dividirAlfaNum(norm)
	if len(brutos) == 0 {
		return nil
	}
	filtrados := make([]string, 0, len(brutos))
	for _, b := range brutos {
		if len(b) >= 2 && !palavrasVazias[b] {
			filtrados = append(filtrados, b)
		}
	}
	if len(filtrados) == 0 {
		return brutos
	}
	return filtrados
}

func raizPT(p string) string {
	for _, suf := range []string{
		"imentos", "imento", "amentos", "amento",
		"idos", "idas", "ados", "adas", "ido", "ida", "ado", "ada",
		"oes", "aes", "ais", "eis", "ao", "al", "es", "s",
	} {
		if len(p)-len(suf) >= 4 && strings.HasSuffix(p, suf) {
			return strings.TrimSuffix(p, suf)
		}
	}
	return p
}

func normalizarModulo(m string) string {
	n := normalizarTextoBusca(m)
	if n == "" {
		return ""
	}
	for _, info := range acesso.ModulosIA() {
		chave := string(info.Chave)
		rotulo := normalizarTextoBusca(info.Nome)
		if n == chave || n == rotulo || strings.HasPrefix(rotulo, n) {
			return chave
		}
	}
	return n
}

func mapaNomesModulos() map[acesso.ModuloIA]string {
	m := make(map[acesso.ModuloIA]string, len(acesso.ModulosIA()))
	for _, info := range acesso.ModulosIA() {
		m[info.Chave] = normalizarTextoBusca(info.Nome)
	}
	return m
}

func modulosDisponiveis(permitidas []ai.ToolDef) []string {
	vistos := map[acesso.ModuloIA]bool{}
	for _, t := range permitidas {
		if e, ok := acesso.EntradaDaIA(acesso.IATipoFerramenta, t.Name); ok {
			vistos[e.Modulo] = true
		}
	}
	var out []string
	for _, info := range acesso.ModulosIA() {
		if vistos[info.Chave] {
			out = append(out, string(info.Chave))
		}
	}
	return out
}

func ordenarToolDefs(tools []ai.ToolDef) {
	slices.SortFunc(tools, func(a, b ai.ToolDef) int { return strings.Compare(a.Name, b.Name) })
}

func leituraOrdenada(in []ai.ToolDef) []ai.ToolDef {
	out := slices.Clone(in)
	ordenarToolDefs(out)
	return out
}
