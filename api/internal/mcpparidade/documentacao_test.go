package mcpparidade

import (
	"sort"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
)

// rotasPublicas é a lista fechada das operações sem `security` (sem sessão): login e recuperação de acesso, retornos de OAuth,
// webhooks e links públicos com token no caminho. Operação nova sem `security` reprova até entrar aqui com o motivo; rota que
// passou a exigir sessão ou deixou de existir também reprova, para a lista não envelhecer.
var rotasPublicas = map[string]string{
	"POST /publico/integracoes/mp-point": "aviso de ordem da maquininha Point: o Mercado Pago chama sem sessão; a assinatura x-signature é a credencial e a ordem é consultada no provedor antes de mudar algo",
	// Entrada, cadastro e recuperação de acesso: quem chama ainda não tem sessão.
	"POST /auth/login":                    "entrar: é onde a sessão nasce",
	"POST /auth/logout":                   "sair: revoga o token de renovação (corpo ou cookie), que vale também com o access token vencido",
	"POST /auth/refresh":                  "renovar sessão: usa o cookie de renovação, não o access token",
	"POST /auth/cadastro":                 "cadastrar empresa: quem chama ainda não tem conta",
	"POST /auth/cupom":                    "prévia do cupom no cadastro: quem chama ainda não tem conta",
	"GET /auth/opcoes":                    "opções da tela de entrada, antes do login",
	"GET /auth/planos":                    "catálogo de planos do cadastro: quem chama ainda não tem conta (404 com a escolha desativada)",
	"GET /auth/codigos":                   "diz à tela de entrada se há código por WhatsApp ou e-mail, antes do login",
	"POST /auth/2fa/codigo/entrada":       "envia o código da 2FA durante a entrada, protegido pelo desafio do login",
	"POST /auth/2fa/configurar":           "liga a 2FA exigida durante a entrada, protegido pelo desafio do login",
	"POST /auth/2fa/configurar/confirmar": "confirma a 2FA da entrada e abre a sessão, protegido pelo desafio do login",
	"POST /auth/2fa/verificar":            "entra com o código da 2FA, protegido pelo desafio do login",
	"POST /auth/senha/esqueci":            "pede o link de nova senha: quem esqueceu não tem sessão",
	"POST /auth/senha/esqueci-codigo":     "pede o código de nova senha: quem esqueceu não tem sessão",
	"POST /auth/senha/redefinir":          "redefine a senha com o token do link do e-mail",
	"POST /auth/senha/redefinir-codigo":   "redefine a senha com o código recebido",
	"POST /auth/email/link":               "confirma o e-mail novo pelo token do botão do e-mail",
	"POST /auth/email/cancelar":           "cancela a troca de e-mail pelo token do link do e-mail",

	// Acesso do contador: mesmo motivo da entrada, com o token do convite ou o desafio da 2FA.
	"POST /contador/login":            "entrada do contador: devolve o desafio da 2FA",
	"POST /contador/2fa/configurar":   "liga a 2FA do contador, protegido pelo desafio da entrada",
	"POST /contador/2fa/verificar":    "confirma a 2FA e abre a sessão do contador",
	"POST /contador/convites/ver":     "mostra o convite pelo token do e-mail",
	"POST /contador/convites/aceitar": "aceita o convite pelo token do e-mail",

	// Passkey do console do dono (desligada por padrão; só no host do console).
	"GET /plataforma/passkey":                 "a tela de entrada do console pergunta se a entrada com passkey está ligada",
	"POST /plataforma/passkey/entrar/iniciar": "desafio WebAuthn de uso único para entrar; 404 com a passkey desligada",
	"POST /auth/passkey/entrar":               "entrada com passkey: a assinatura do autenticador é a credencial; 404 com a passkey desligada",

	// Retornos de OAuth: o provedor redireciona o navegador, sem o cabeçalho Authorization.
	"GET /canais/retorno/{canal}":     "retorno da autorização do canal de venda, validado pelo state",
	"GET /integracoes/retorno/{rota}": "retorno da autorização da integração, validado pelo state",

	// Webhooks: o remetente se autentica pela assinatura ou pelo token do caminho.
	"POST /canais/avisos/{canal}":                                 "aviso do canal de venda: o corpo não é confiado, o sistema busca o dado no canal com o token da conta",
	"POST /publico/bancos/{banco}/{tenant}/{conexao}/{token}":     "aviso de pagamento do banco, com o token da conexão no caminho",
	"POST /publico/bancos/{banco}/{tenant}/{conexao}/{token}/pix": "aviso de Pix do banco, com o token da conexão no caminho",
	"POST /publico/integracoes/mp/{tenant}/{conexao}/{token}":     "aviso do Mercado Pago, com o token da conexão no caminho",
	"POST /publico/telegram/{webhook_id}":                         "updates do Telegram: o segredo do bot vem no cabeçalho X-Telegram-Bot-Api-Secret-Token (conferido antes de ler o corpo) e o endereço do bot próprio é aleatório",
	"POST /publico/cobranca/asaas":                                "avisos do Asaas, com o segredo compartilhado no cabeçalho, não a sessão",
	"POST /publico/email/brevo-webhook":                           "eventos de entrega da Brevo, com o segredo compartilhado no cabeçalho, não a sessão",
	"POST /publico/whatsapp/evolution":                            "mensagens da Evolution API, com o segredo compartilhado no cabeçalho, não a sessão",

	// Links públicos com token no caminho, abertos por cliente, fornecedor ou contador sem conta.
	"GET /agenda/ical/{arquivo}":                       "feed iCal lido pelo aplicativo de calendário, com o token no nome do arquivo",
	"GET /publico/consentimento/{token}":               "preferências de promoções pelo link do e-mail",
	"POST /publico/consentimento/{token}":              "confirma as preferências de promoções pelo link do e-mail",
	"GET /publico/descadastro/{token}":                 "mostra o descadastro de promoções pelo link do e-mail",
	"POST /publico/descadastro/{token}":                "descadastro em um clique (List-Unsubscribe-Post)",
	"POST /publico/descadastro/{token}/confirmar":      "confirma as preferências no descadastro pelo link do e-mail",
	"POST /publico/descadastro/{token}/motivo":         "motivo opcional do descadastro pelo link do e-mail",
	"GET /publico/email/descadastro":                   "confirmação do descadastro de avisos, com o token na query",
	"POST /publico/email/descadastro":                  "descadastro de avisos da plataforma pelo link do e-mail",
	"POST /auth/suporte/entrar":                        "troca o código de uso único do acesso de suporte (CD-17) pelo token; o código é o segredo",
	"GET /publico/marketing/imagem/{token}":            "imagem da promoção aberta no e-mail do destinatário",
	"GET /publico/marketing/logo/{token}":              "logo da promoção aberto no e-mail do destinatário",
	"GET /publico/marketing/mensagem/{token}":          "mensagem da promoção vista no navegador pelo link do e-mail",
	"GET /publico/cotacoes/{token}":                    "cotação vista pelo fornecedor pelo link",
	"PUT /publico/cotacoes/{token}":                    "fornecedor responde a cotação pelo link",
	"GET /publico/pedidos-compra/{token}":              "pedido de compra visto pelo fornecedor pelo link",
	"GET /publico/pedidos-compra/{token}/pdf":          "PDF do pedido de compra pelo link do fornecedor",
	"POST /publico/pedidos-compra/{token}/confirmar":   "fornecedor confirma o pedido e a previsão de entrega pelo link",
	"GET /publico/notas/{token}/danfe":                 "DANFE pelo link público da nota",
	"GET /publico/notas/{token}/danfe/pdf":             "PDF do DANFE pelo link público da nota",
	"GET /publico/nfse/{token}/danfse":                 "PDF do DANFSe pelo link público da NFS-e",
	"GET /publico/pacote-contador/{token}":             "pacote do contador pelo link do e-mail",
	"GET /publico/exportacao-empresa/{token}":          "ZIP da exportação dos dados da empresa pelo link de uso único (vale 2 minutos), gerado depois de reconfirmar a senha (EXP-01)",
	"GET /publico/pedidos/{token}":                     "orçamento ou venda pelo link enviado ao cliente",
	"POST /publico/pedidos/{token}/assinar":            "cliente aceita e assina o documento pelo link",
	"PUT /publico/pedidos/{token}/opcionais":           "cliente escolhe os itens opcionais pelo link (ORC-03)",
	"GET /publico/catalogo/{token}":                    "catálogo de produtos e preços pelo link enviado ao cliente",
	"GET /publico/catalogo/{token}/pdf":                "catálogo em PDF pelo link enviado ao cliente",
	"GET /publico/catalogo/{token}/foto/{foto_id}":     "miniatura de um produto do catálogo pelo link enviado ao cliente",
	"POST /publico/pedidos/{token}/abertura":           "sinal que a página pública do orçamento envia quando uma pessoa a abre (CRM-G12); o visitante não tem sessão",
	"GET /publico/portal/{token}":                      "portal do cliente pelo link",
	"GET /publico/status":                              "status público da plataforma, por componente, sem dado de empresa (CD-19); 404 enquanto o dono não publica",
	"GET /publico/leads/{token}":                       "textos e campos do formulário público de leads pelo link do site da empresa (CRM-G10)",
	"POST /publico/leads/{token}":                      "visitante envia o formulário público de leads, com desafio Turnstile e limite por IP e por empresa (CRM-G10)",
	"GET /publico/satisfacao/{token}":                  "pesquisa de satisfação pelo link do e-mail (NPS-01)",
	"POST /publico/satisfacao/{token}":                 "cliente responde a pesquisa de satisfação pelo link (NPS-01)",
	"GET /publico/portal/{token}/boletos/{id}":         "2ª via do boleto no portal do cliente",
	"GET /publico/portal/{token}/notas/{id}/danfe/pdf": "DANFE em PDF no portal do cliente",
	"GET /publico/portal/{token}/notas/{id}/xml":       "XML da nota no portal do cliente",

	// Configuração do navegador antes do login.
	"GET /publico/observabilidade": "configuração pública da observabilidade do navegador, lida antes do login",
	// Máquina a máquina.
	"POST /entrada/xml": "XML de compras por e-mail (CON-10): só o Worker do Cloudflare, com assinatura HMAC e carimbo de 5 minutos",
}

// Regra 1 (API desde o início) e MCP: toda operação do OpenAPI tem resumo (summary), etiqueta (tag) e `security`, salvo as
// rotas públicas da lista fechada acima. A etiqueta agrupa as operações na documentação e nos domínios de paridade; o resumo é o
// que o cliente da API lê; `security` é o que faz o middleware exigir o Bearer. Sem banco. API-01b (fila 398).
func faltasDeDocumentacao(ops []operacao, publicas map[string]string) []string {
	var faltas []string
	vistas := map[string]bool{}
	for _, o := range ops {
		chave := o.Metodo + " " + o.Caminho
		ref := chave + " (" + o.ID + ")"
		if strings.TrimSpace(o.Resumo) == "" {
			faltas = append(faltas, ref+": sem summary")
		}
		if !o.Etiquetada {
			faltas = append(faltas, ref+": sem tags")
		}
		_, publica := publicas[chave]
		vistas[chave] = true
		switch {
		case !o.Protegida && !publica:
			faltas = append(faltas, ref+": sem security e fora da lista de rotas públicas")
		case o.Protegida && publica:
			faltas = append(faltas, ref+": exige sessão, mas está na lista de rotas públicas: remova de lá")
		}
	}
	for chave, motivo := range publicas {
		if !vistas[chave] {
			faltas = append(faltas, chave+": está na lista de rotas públicas, mas não existe mais no OpenAPI")
		}
		if strings.TrimSpace(motivo) == "" {
			faltas = append(faltas, chave+": rota pública sem motivo")
		}
	}
	sort.Strings(faltas)
	return faltas
}

func TestOperacoesDocumentadasEProtegidas(t *testing.T) {
	a, _ := montar(t)
	if faltas := faltasDeDocumentacao(operacoes(t, a.API.OpenAPI()), rotasPublicas); len(faltas) > 0 {
		t.Errorf("operações incompletas no OpenAPI (declare Summary, Tags e Security no huma.Operation; rota pública de verdade entra em rotasPublicas com o motivo):\n  %s",
			strings.Join(faltas, "\n  "))
	}
}

// Prova que o teste acima reprova: operações plantadas sem resumo, sem etiqueta e sem security, uma pública protegida e uma
// pública que não existe são acusadas; a pública listada e a protegida completa passam.
func TestFaltasDeDocumentacaoAcusaOperacaoIncompleta(t *testing.T) {
	bearer := []map[string][]string{{"bearer": {}}}
	api := &huma.OpenAPI{Paths: map[string]*huma.PathItem{
		"/ok":          {Get: &huma.Operation{OperationID: "ok", Summary: "Ok", Tags: []string{"T"}, Security: bearer}},
		"/publica":     {Post: &huma.Operation{OperationID: "publica", Summary: "Pública", Tags: []string{"T"}}},
		"/semresumo":   {Post: &huma.Operation{OperationID: "sem-resumo", Tags: []string{"T"}, Security: bearer}},
		"/semtag":      {Put: &huma.Operation{OperationID: "sem-tag", Summary: "Sem tag", Security: bearer}},
		"/semsecurity": {Delete: &huma.Operation{OperationID: "sem-security", Summary: "Sem security", Tags: []string{"T"}}},
		"/protegida":   {Patch: &huma.Operation{OperationID: "protegida", Summary: "Protegida", Tags: []string{"T"}, Security: bearer}},
	}}
	publicas := map[string]string{
		"POST /publica":    "plantada",
		"PATCH /protegida": "plantada",
		"GET /sumiu":       "plantada",
	}
	faltas := faltasDeDocumentacao(operacoes(t, api), publicas)
	esperadas := []string{
		"DELETE /semsecurity (sem-security): sem security e fora da lista de rotas públicas",
		"GET /sumiu: está na lista de rotas públicas, mas não existe mais no OpenAPI",
		"PATCH /protegida (protegida): exige sessão, mas está na lista de rotas públicas: remova de lá",
		"POST /semresumo (sem-resumo): sem summary",
		"PUT /semtag (sem-tag): sem tags",
	}
	if strings.Join(faltas, "\n") != strings.Join(esperadas, "\n") {
		t.Errorf("faltas acusadas:\n  %s\nesperadas:\n  %s", strings.Join(faltas, "\n  "), strings.Join(esperadas, "\n  "))
	}
}
