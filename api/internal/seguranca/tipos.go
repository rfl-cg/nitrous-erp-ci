// Package seguranca (S-09) avisa quem administra a empresa quando alguém tenta invadir ou muda algo sensível: força
// bruta no login, aparelho novo de administrador, mudanças de permissão e de acesso e varredura de rotas. O alerta nasce na
// transação do fato (ou, nos sensores de login e de rotas, em segundo plano), vira o evento «seguranca.alerta» e sai pelo
// sino e pelo e-mail da empresa. Nunca leva senha, token ou chave; o IP guardado e enviado é mascarado.
package seguranca

import (
	"net/netip"
	"strings"
	"time"
)

// Tipos de alerta (o nome é o contrato com a tela e com o MCP: só se acrescenta).
const (
	LoginForcaBruta           = "login_forca_bruta"
	LoginBloqueado            = "login_bloqueado"
	LoginAparelhoNovo         = "login_aparelho_novo"
	PermissaoAlterada         = "permissao_alterada"
	AdminCriado               = "admin_criado"
	DuasEtapasDesligada       = "duas_etapas_desligada"
	DuasEtapasRedefinida      = "duas_etapas_redefinida"
	CelularAlterado           = "celular_alterado"
	DuasEtapasCodigoLigada    = "duas_etapas_codigo_ligada"
	DuasEtapasCodigoDesligada = "duas_etapas_codigo_desligada"
	ChaveAPICriada            = "chave_api_criada"
	ConexaoMCPCriada          = "conexao_mcp_criada"
	RestricaoAcessoMudada     = "restricao_acesso_alterada"
	VarreduraDeRotas          = "varredura_rotas"
	ExportacaoPedida          = "exportacao_empresa_pedida"
	ExportacaoBaixada         = "exportacao_empresa_baixada"
	SessaoAparelhoBloqueado   = "sessao_aparelho_bloqueado"
	SessaoLimiteExcedido      = "sessao_limite_excedido"
	EmergenciaAtivada         = "emergencia_ativada"
	EmergenciaEncerrada       = "emergencia_encerrada"
	EmergenciaSemRevisao      = "emergencia_sem_revisao"
	ExportacaoVolume          = "exportacao_volume"
	ClientesVarredura         = "clientes_varredura"
	AcessoForaPadrao          = "acesso_fora_padrao"
	AparelhoNovoExportacao    = "aparelho_novo_exportacao"
	LimiteFatiamento          = "limite_fatiamento"
	LimiteNoTeto              = "limite_no_teto"
	CancelamentoPosComissao   = "cancelamento_pos_comissao"
	PermissaoJanela           = "permissao_janela"
	NegacoesRajada            = "negacoes_rajada"
	DelegacaoCriada           = "delegacao_criada"
	DelegacaoIniciada         = "delegacao_iniciada"
	DelegacaoEncerrada        = "delegacao_encerrada"
	DelegacaoRevogada         = "delegacao_revogada"
	IAGastoPico               = "ia_gasto_pico"
	IASondagem                = "ia_sondagem"
	AprovacaoCarimbo          = "aprovacao_carimbo"
	AprovacaoCircular         = "aprovacao_circular"
	DelegacaoCadeia           = "delegacao_cadeia"
)

const (
	SevAlta  = "alta"
	SevMedia = "media"
	SevBaixa = "baixa"
)

// TipoAlertaSeguranca descreve um tipo de alerta: o que a empresa liga ou desliga na tela de segurança.
type TipoAlertaSeguranca struct {
	Chave      string `json:"chave"`
	Nome       string `json:"nome"`
	Descricao  string `json:"descricao"`
	Grupo      string `json:"grupo" doc:"Seção da tela de configuração"`
	Severidade string `json:"severidade" enum:"alta,media,baixa"`
	// Janela é o tempo em que o mesmo fato gera um alerta só.
	Janela time.Duration `json:"-"`
	// Fixo (PERM-26): o alerta não se desliga, ignora a lista de destinatários e sai pelo sino e pelo e-mail mesmo que a empresa os tenha
	// desligado: a emergência nunca é silenciosa. Fica fora da tela de configuração.
	Fixo bool `json:"-"`
}

// maior que o tempo desde 1970: a janela é sempre a mesma e só a chave separa um alerta do outro
const janelaPorChave = 100 * 365 * 24 * time.Hour

var tipos = []TipoAlertaSeguranca{
	{LoginForcaBruta, "Tentativas com senha incorreta", "Várias senhas incorretas para a mesma conta ou a partir da mesma rede", "Entrada", SevAlta, 15 * time.Minute, false},
	{LoginBloqueado, "Entrada bloqueada por excesso de tentativas", "O limite de tentativas bloqueou o acesso de uma conta", "Entrada", SevAlta, 15 * time.Minute, false},
	{LoginAparelhoNovo, "Administrador entrou de um aparelho novo", "Rede ou navegador ainda não utilizado pelo usuário", "Entrada", SevMedia, time.Minute, false},
	{SessaoAparelhoBloqueado, "Aparelho bloqueado tentou entrar", "Entrada recusada por um aparelho que o administrador bloqueou", "Entrada", SevAlta, 5 * time.Minute, false},
	{SessaoLimiteExcedido, "Limite de sessões atingido", "Um usuário excedeu o número de sessões abertas permitido ao grupo", "Entrada", SevMedia, 5 * time.Minute, false},
	{PermissaoAlterada, "Permissões de um grupo alteradas", "Mudança das permissões de um grupo de acesso", "Acessos", SevAlta, 5 * time.Minute, false},
	{AdminCriado, "Novo administrador", "Usuário criado ou promovido a um grupo que administra o sistema", "Acessos", SevAlta, 5 * time.Minute, false},
	{DuasEtapasDesligada, "Verificação em duas etapas desativada", "Um usuário desativou a própria verificação", "Acessos", SevAlta, 5 * time.Minute, false},
	{DuasEtapasRedefinida, "Verificação em duas etapas redefinida", "Um administrador redefiniu a verificação de outro usuário", "Acessos", SevAlta, 5 * time.Minute, false},
	{CelularAlterado, "Celular de uma conta alterado", "Um usuário cadastrou, alterou ou removeu o celular usado para receber códigos por WhatsApp", "Acessos", SevAlta, 5 * time.Minute, false},
	{DuasEtapasCodigoLigada, "Código por WhatsApp ativado como segundo fator", "Um usuário passou a receber o código da verificação em duas etapas por WhatsApp", "Acessos", SevMedia, 5 * time.Minute, false},
	{DuasEtapasCodigoDesligada, "Código por WhatsApp desativado", "Um usuário deixou de receber o código da verificação em duas etapas por WhatsApp", "Acessos", SevAlta, 5 * time.Minute, false},
	{ChaveAPICriada, "Chave de API criada", "Nova chave de acesso para agentes de IA (MCP)", "Acessos", SevMedia, time.Minute, false},
	{ConexaoMCPCriada, "Aplicativo conectado ao MCP", "Um aplicativo recebeu acesso à empresa pelo login do MCP", "Acessos", SevMedia, time.Minute, false},
	{RestricaoAcessoMudada, "Restrição de IP ou de horário alterada", "Mudança da lista de IPs ou do horário de acesso de um funcionário", "Acessos", SevMedia, 5 * time.Minute, false},
	{ExportacaoPedida, "Exportação dos dados da empresa solicitada", "Um administrador solicitou o ZIP com todos os dados da empresa", "Acessos", SevAlta, time.Minute, false},
	{ExportacaoBaixada, "Exportação dos dados da empresa baixada", "Um administrador baixou o ZIP com todos os dados da empresa", "Acessos", SevAlta, time.Minute, false},
	{VarreduraDeRotas, "Muitos acessos negados de um mesmo IP", "Dezenas de respostas 401 (sem login válido) numa hora, típico de varredura", "Rotas", SevMedia, time.Hour, false},
	{EmergenciaAtivada, "Acesso de emergência ativado", "Um usuário liberou para si o acesso total por tempo limitado", "Acessos", SevAlta, time.Minute, true},
	{EmergenciaEncerrada, "Acesso de emergência encerrado", "O acesso de emergência terminou; consulte o relatório das ações realizadas", "Acessos", SevAlta, time.Minute, true},
	{ExportacaoVolume, "Exportação muito acima do normal", "Linhas exportadas num dia acima do habitual da pessoa", "Comportamento", SevAlta, 24 * time.Hour, false},
	{ClientesVarredura, "Extração em massa de clientes", "Centenas de clientes diferentes abertos em poucos minutos", "Comportamento", SevAlta, 30 * time.Minute, false},
	{AcessoForaPadrao, "Acesso fora do horário habitual", "Dado sensível aberto num horário em que a pessoa nunca trabalhou nos últimos 30 dias", "Comportamento", SevMedia, time.Hour, false},
	{AparelhoNovoExportacao, "Exportação num aparelho novo", "Exportação feita num aparelho visto pela primeira vez recentemente", "Comportamento", SevAlta, time.Hour, false},
	{LimiteFatiamento, "Vendas fracionadas", "Três vendas para o mesmo cliente próximas do limite livre", "Comportamento", SevAlta, 24 * time.Hour, false},
	{LimiteNoTeto, "Teto mensal quase atingido", "Consumo elevado antes do dia 10", "Comportamento", SevMedia, 30 * 24 * time.Hour, false},
	{CancelamentoPosComissao, "Cancelamentos após comissão", "Vendas com comissão fechada canceladas ou devolvidas em 24 horas", "Comportamento", SevAlta, 24 * time.Hour, false},
	{PermissaoJanela, "Permissão retirada logo após o uso", "Ação sensível entre a concessão e a retirada de uma permissão individual", "Comportamento", SevAlta, 24 * time.Hour, false},
	{NegacoesRajada, "Rajada de acessos recusados", "Muitas recusas de permissão em poucos minutos, típico de sondagem", "Comportamento", SevMedia, 10 * time.Minute, false},
	{DelegacaoCriada, "Delegação criada", "Um usuário delegou parte do próprio acesso a outro usuário por tempo limitado", "Acessos", SevMedia, time.Minute, true},
	{DelegacaoIniciada, "Delegação começou", "O prazo de uma delegação de acesso começou", "Acessos", SevBaixa, time.Minute, true},
	{DelegacaoEncerrada, "Delegação terminou", "O prazo de uma delegação de acesso terminou", "Acessos", SevBaixa, time.Minute, true},
	{DelegacaoRevogada, "Delegação revogada", "Uma delegação de acesso foi cancelada antes do fim", "Acessos", SevMedia, time.Minute, true},
	{IAGastoPico, "Gasto de IA fora do normal", "Consumo diário de IA do usuário acima do habitual: possível abuso ou uso automatizado da sessão", "Comportamento", SevAlta, 24 * time.Hour, false},
	{IASondagem, "Sondagem das ferramentas de IA", "Muitas ferramentas de IA recusadas por estarem fora do perfil em poucos minutos", "Comportamento", SevAlta, 30 * time.Minute, false},
	// a janela longa deixa a chave (pessoa e dia, par e mês, ou o conjunto de delegantes) decidir o que já foi avisado
	{AprovacaoCarimbo, "Decisões de aprovação em sequência rápida", "Muitas aprovações ou recusas no dia, em sequência", "Comportamento", SevMedia, janelaPorChave, false},
	{AprovacaoCircular, "Aprovações cruzadas", "Dois usuários aprovando várias vezes as solicitações um do outro no mesmo mês", "Comportamento", SevAlta, janelaPorChave, false},
	{DelegacaoCadeia, "Delegações concentradas em um usuário", "Um usuário com acessos delegados por vários outros ao mesmo tempo", "Comportamento", SevMedia, janelaPorChave, false},
	{EmergenciaSemRevisao, "Revisão de emergência atrasada", "Uma emergência excedeu 7 dias sem a revisão de outro administrador", "Acessos", SevAlta, 24 * time.Hour, true},
}

// Tipos devolve o catálogo na ordem da tela.
func Tipos() []TipoAlertaSeguranca { return append([]TipoAlertaSeguranca(nil), tipos...) }

func tipoDe(chave string) (TipoAlertaSeguranca, bool) {
	for _, t := range tipos {
		if t.Chave == chave {
			return t, true
		}
	}
	return TipoAlertaSeguranca{}, false
}

// redeDe devolve a rede do IP que identifica o aparelho: /24 no IPv4 e /48 no IPv6 (o IP de casa muda dentro dela).
func redeDe(ip string) string {
	a, err := netip.ParseAddr(strings.TrimSpace(ip))
	if err != nil {
		return ""
	}
	a = a.Unmap()
	bits := 48
	if a.Is4() {
		bits = 24
	}
	p, err := a.Prefix(bits)
	if err != nil {
		return ""
	}
	return p.String()
}

// ResumirNavegador é o rótulo curto do aparelho para a lista de sessões («Chrome em Android»); vazio quando não há User-Agent.
func ResumirNavegador(ua string) string {
	if strings.TrimSpace(ua) == "" {
		return ""
	}
	return familiaNavegador(ua)
}

// familiaNavegador resume o User-Agent em «Chrome em Windows»: o texto inteiro muda a cada versão e não deve ser guardado.
func familiaNavegador(ua string) string {
	l := strings.ToLower(ua)
	nav := "Navegador"
	for _, n := range []struct{ marca, nome string }{{"edg/", "Edge"}, {"opr/", "Opera"}, {"firefox/", "Firefox"}, {"chrome/", "Chrome"}, {"crios/", "Chrome"}, {"safari/", "Safari"}} {
		if strings.Contains(l, n.marca) {
			nav = n.nome
			break
		}
	}
	so := ""
	for _, n := range []struct{ marca, nome string }{{"android", "Android"}, {"iphone", "iOS"}, {"ipad", "iOS"}, {"windows", "Windows"}, {"mac os", "macOS"}, {"linux", "Linux"}} {
		if strings.Contains(l, n.marca) {
			so = n.nome
			break
		}
	}
	if so == "" {
		return nav
	}
	return nav + " em " + so
}

// RegistrarTipo acrescenta um tipo de alerta ao catálogo (só na subida, em init ou na montagem do app). Serve aos pacotes que trazem a própria
// regra de anomalia (as de aprovação, de limite e de IA) sem editar este arquivo. Tipo repetido é ignorado.
func RegistrarTipo(t TipoAlertaSeguranca) {
	if _, ok := tipoDe(t.Chave); !ok {
		tipos = append(tipos, t)
	}
}
