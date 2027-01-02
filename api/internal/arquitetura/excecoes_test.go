package arquitetura

// Listas de exceções das regras de arquitetura (arquivo -> justificativa de uma linha). Só encolhem:
// pagar a dívida (BACKLOG, TD-RULE1-* e TD-01) é tirar a linha daqui.

var excecoesHandlerBanco = map[string]string{}

var excecoesServiceNetHTTP = map[string]string{
	"internal/cadastros/anexos.go":                    "http.DetectContentType só para validar o tipo do arquivo (sem servidor HTTP)",
	"internal/cadastros/logo.go":                      "http.DetectContentType só para validar a imagem (sem servidor HTTP)",
	"internal/canais/avisos.go":                       "só o tipo http.Header de cabeçalhos de resposta de provedor",
	"internal/canais/conector/chamada.go":             "só tipos e constantes de HTTP (cabeçalhos e status) da chamada ao provedor do canal; sem servidor",
	"internal/canais/conector/conector.go":            "só o tipo http.Header no contrato do conector (cabeçalhos do provedor)",
	"internal/conversa/stt_openai.go":                 "cliente de saída da transcrição de voz (CO-03; URL validada e rede.ClienteHostFixo); só o http.Client e a requisição, sem servidor",
	"internal/concorrentes/service.go":                "http.DetectContentType só para validar a imagem (sem servidor HTTP)",
	"internal/financeiro/bancoapi_boleto.go":          "só constantes de status HTTP para classificar resposta do banco",
	"internal/google/cliente.go":                      "cliente de saída das APIs do Google (CON-08; rede.ClienteHostFixo); só o http.Client e tipos/constantes de HTTP, sem servidor",
	"internal/google/falso.go":                        "servidor falso do Google Agenda e Planilhas de dev e teste (http.Handler montado em /v1/teste/email-oauth); não é service de negócio",
	"internal/google/falso_graph.go":                  "servidor falso do Microsoft Graph (Outlook Agenda, CRM-G14) de dev e teste (http.Handler junto do falso do Google); não é service de negócio",
	"internal/google/graph.go":                        "cliente de saída do Microsoft Graph (CRM-G14; rede.ClienteHostFixo); só o http.Client e tipos/constantes de HTTP, sem servidor",
	"internal/itens/lista.go":                         "http.DetectContentType só para validar a imagem (sem servidor HTTP)",
	"internal/marketing/fila.go":                      "só constantes de status HTTP para classificar resposta do provedor",
	"internal/plataforma/atualizacoes_fontes.go":      "cliente de saída dos registros públicos de versões e da base OSV (CD-24; rede.ClienteHostFixo); só o http.Client e tipos/constantes de HTTP, sem servidor",
	"internal/plataforma/dominio.go":                  "cliente de saída do registro do domínio (CD-30; endereços fixos do RDAP); só a requisição e o status, sem servidor",
	"internal/plataforma/ia.go":                       "cliente de saída (uso de IA); migrar para platform/rede (TD-01)",
	"internal/plataforma/medidor.go":                  "middleware HTTP do medidor; arquivo de infraestrutura, não é service de negócio",
	"internal/plataforma/sentry.go":                   "cliente de saída (Sentry, antes em erros.go); migrar para platform/rede (TD-01)",
	"internal/plataforma/vps.go":                      "cliente de saída da API da VPS (TD-01)",
	"internal/platform/httpapi/clientip.go":           "middleware HTTP; pacote de infraestrutura do servidor",
	"internal/platform/httpapi/corpo_interrompido.go": "middleware HTTP; pacote de infraestrutura do servidor",
	"internal/platform/httpapi/seguranca.go":          "middleware HTTP; pacote de infraestrutura do servidor",
	"internal/platform/mail/brevo_api.go":             "cliente de saída da Brevo (host fixo) (TD-01)",
	"internal/rotas/mapas.go":                         "cliente de saída Nominatim/OSRM (TD-01)",
	"internal/rotas/mapas_proprios.go":                "cliente de saída do Valhalla/Photon próprios (usa platform/rede com PermitirLocal; só os tipos e métodos de http.Request)",
	"internal/telegram/api.go":                        "cliente de saída da Bot API do Telegram (host fixo, rede.ClienteHostFixo); só tipos e constantes de HTTP",
	"internal/telegram/falso.go":                      "servidor falso do Telegram de dev e teste (http.Handler montado em /v1/teste/telegram); não é service de negócio",
	"internal/webhooks/entrega.go":                    "entrega de webhook de saída (http.NewRequest); passa pelo SSRF de platform/rede no cliente injetado",
	"internal/webhooks/webhooks.go":                   "campo *http.Client injetado (cliente de saída de platform/rede)",
}

var excecoesSchemaDuplicado = map[string]string{
	"Mensagem em internal/assistente, internal/platform/mensageria, internal/platform/whatsapp":                                                                "o fecho por AST segue todos os campos e superestima; a API sobe sem pânico, então só um chega ao OpenAPI; renomear ao mexer",
	"Acao em internal/conversa, internal/plataforma":                                                                                                           "alcançado só por assinatura de função auxiliar ou interface, sem virar schema do mesmo documento (a API sobe sem pânico); renomear ao expor",
	"Falso em internal/google, internal/integracoes/correios, internal/integracoes/jadlog, internal/integracoes/melhorenvio, internal/integracoes/mercadopago": "servidor falso de dev e teste (http.Handler montado em /v1/teste/...); não é schema da API",
	"Anexo em internal/ai, internal/cadastros, internal/platform/mail":                                                                                         "alcançado só por assinatura de função auxiliar ou interface, sem virar schema do mesmo documento (a API sobe sem pânico); renomear ao expor",
	"Filtro em internal/cadastros, internal/itens":                                                                                                             "alcançado só por assinatura de função auxiliar ou interface, sem virar schema do mesmo documento (a API sobe sem pânico); renomear ao expor",
	"Leitor em internal/concorrentes, internal/prospeccao":                                                                                                     "alcançado só por assinatura de função auxiliar ou interface, sem virar schema do mesmo documento (a API sobe sem pânico); renomear ao expor",
	"Pedido em internal/relatorios, internal/vendas":                                                                                                           "alcançado só por assinatura de função auxiliar ou interface, sem virar schema do mesmo documento (a API sobe sem pânico); renomear ao expor",
	"Tipo em internal/aprovacao, internal/itens, internal/migracao, internal/numeracao":                                                                        "alcançado só por assinatura de função auxiliar ou interface, sem virar schema do mesmo documento (a API sobe sem pânico); renomear ao expor",
}

var excecoesClienteHTTP = map[string]string{
	"internal/adquirentes/stone/cliente.go":     "API da Stone (host fixo, chave do lojista) (TD-01)",
	"internal/integracoes/httpjson/httpjson.go": "cliente JSON comum dos conectores de host fixo (TD-01)",
	"internal/ai/providers.go":                  "provedores de IA (hosts fixos) (TD-01)",
	"internal/ai/stream.go":                     "provedores de IA em fluxo (hosts fixos; sem timeout total, o contexto encerra) (TD-01)",
	"internal/app/cfaccess.go":                  "JWKS do Cloudflare Access (host fixo) (TD-01)",
	"internal/cargaapi/medir.go":                "gerador de carga: só fala com a API local (127.0.0.1 ou localhost), que platform/rede recusaria (PERF-02)",
	"internal/consultas/consultas.go":           "consulta de CNPJ/CEP em provedores de host fixo (TD-01)",
	"internal/integracoes/mercadopago/falso.go": "servidor falso de dev/teste do Mercado Pago (TD-01)",
	"internal/migracao/gestaoclick/cliente.go":  "API do GestãoClick; usa a chave do cliente, host fixo (TD-01)",
	"internal/plataforma/vps.go":                "API da VPS (host fixo) (TD-01)",
	"internal/platform/mail/brevo_api.go":       "API da Brevo (host fixo) (TD-01)",
	"internal/platform/whatsapp/evolution.go":   "URL da Evolution configurável por empresa: risco de SSRF; migrar para platform/rede primeiro (TD-01)",
	"internal/rotas/mapas.go":                   "Nominatim/OSRM com URL de configuração (TD-01)",
}

// MONEY-01: usos de strconv.ParseFloat que não leem dinheiro nem quantidade.
var excecoesParseFloat = map[string]string{
	"internal/mcpserver/server.go":         "minimum/maximum das tags para o JSON Schema das ferramentas (float64 do jsonschema), não é valor",
	"internal/assistente/acoes.go":         "cópia só para o validador de JSON Schema, que exige float64; o serviço recebe o json.Number original",
	"internal/canais/conector/chamada.go":  "cabeçalho Retry-After (segundos de espera), não é valor",
	"internal/cadastros/planilhas_xlsx.go": "número de série de data do Excel, que a excelize exige como float64",
	"internal/plataforma/vps.go":           "carga de CPU e uso de disco do servidor (métrica), não é valor",
	"internal/platform/observ/observ.go":   "taxa de amostragem do Sentry/OTel (config), não é valor",
	"internal/platform/observ/web.go":      "taxa de amostragem do Sentry no navegador (config), não é valor",
	"internal/rotas/mapas.go":              "coordenadas (latitude e longitude), não é valor",
}
