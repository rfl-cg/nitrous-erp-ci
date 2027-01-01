package integracoes

// Catálogo fixo das integrações (INT-00), no mesmo estilo de apps/web/src/shell/modules.ts: o que cada uma faz, o que precisa,
// onde aparece e como se conecta. O estado de cada empresa (conectada, com erro…) vem das conexões, nunca daqui; o que é daqui é só
// a situação do catálogo (disponível, em breve, requer contrato). Textos da prévia aprovada (design/integracoes-preview.html).

// Situações do catálogo e estados derivados de cada cartão.
const (
	EstConectada  = "conectada"
	EstDisponivel = "disponivel"
	EstErro       = "erro"
	EstEmBreve    = "em_breve"
	EstContrato   = "requer_contrato"
)

// Fontes do estado: de onde a Central lê as conexões.
const (
	FonteGenerica  = "generica"   // tabelas integracoes_*
	FonteCanais    = "canais"     // mkt_contas (Mercado Livre, Magalu, Amazon): adaptador somente leitura
	FonteBancos    = "bancos_api" // banco_api_conexoes (Banco Inter): adaptador somente leitura
	FonteNativo    = "nativo"     // documento do Nitrous (MDF-e): não há conexão a fazer
	FonteArquivo   = "arquivo"    // a adquirente entrega um arquivo que se importa na tela do módulo (Cielo): não há conexão a fazer
	FonteAutomacao = "automacao"  // webhooks criados pelo Zapier, Make ou n8n (CON-06): adaptador somente leitura sobre `webhooks.origem`
)

// Formas de autenticação.
const (
	AuthOAuth    = "oauth"
	AuthChaves   = "chaves"
	AuthCert     = "certificado"
	AuthContrato = "contrato"
	AuthNativo   = "nativo"
	AuthBreve    = "em_breve"
)

// IntegRequisito é uma linha de «o que você precisa».
type IntegRequisito struct {
	Icone  string `json:"icone" doc:"Nome do ícone (user, coin, key, shield, contract, doc)"`
	Titulo string `json:"titulo"`
	Texto  string `json:"texto"`
}

// IntegPasso é um passo do guia «como conectar» (as plataformas de automação).
type IntegPasso struct {
	Titulo string `json:"titulo"`
	Texto  string `json:"texto"`
}

// IntegOnde é uma tela onde a integração aparece.
type IntegOnde struct {
	Rotulo string `json:"rotulo" doc:"Caminho na interface, ex.: Vendas online › Canais conectados"`
	Icone  string `json:"icone"`
}

type metadado struct {
	ID, Nome, Monograma, Categoria string
	Selos                          []string
	Descricao                      string
	Situacao                       string // do catálogo: disponivel | em_breve | requer_contrato
	Fonte                          string
	Auth                           string
	Faz                            []string
	Precisa                        []IntegRequisito
	Onde                           []IntegOnde
	Custo                          string
	Fase                           string
	Guia                           []IntegPasso
	// PermOrigem: a permissão do módulo de origem que também é exigida para conectar (a Central não abre atalho de acesso).
	PermOrigem string
	// PermVerOrigem: quem tem esta permissão vê as contas e a atividade do módulo de origem.
	PermVerOrigem string
	RotaConfig    string // tela de uso e configuração que já existe
	RotuloConfig  string
	// ProvedorCanal é o identificador do canal em mkt_contas e BancoCodigo o do banco em banco_api_conexoes.
	ProvedorCanal string
	// ExigeCredenciais: cartão de canal que só conecta quando o servidor tem o aplicativo do Nitrous no canal (client id e secret no
	// ambiente); sem isso vem com aguardando_credenciais, como os conectores genéricos. O Mercado Livre segue como sempre.
	ExigeCredenciais bool
	BancoCodigo      string
	// Pessoal: a conexão é da conta de UMA pessoa (o Google Agenda dela, CON-08), não da empresa. Qualquer pessoa logada conecta a
	// própria conta (sem integracoes.configurar); desconectar e testar valem para quem conectou e para quem administra integrações.
	Pessoal bool
}

// Categorias, na ordem em que a Central mostra.
var Categorias = []string{"Financeiro", "Logística", "E-commerce", "Vendas", "Gestão", "Automação"}

var catalogo = []metadado{
	{ID: "ml", Nome: "Mercado Livre", Monograma: "ML", Categoria: "E-commerce", Situacao: EstDisponivel, Fonte: FonteCanais, Auth: AuthOAuth,
		Descricao:  "Anúncios, estoque, preço, pedidos e nota fiscal do Mercado Livre dentro do Nitrous.",
		Faz:        []string{"Importa os pedidos como pedidos do Nitrous, com o intermediador na NF-e", "Mantém estoque e preço dos anúncios atualizados nos dois sentidos", "Envia a NF-e ao Mercado Livre e importa etiquetas, perguntas e tarifas"},
		Precisa:    []IntegRequisito{{"user", "Conta de vendedor do Mercado Livre", "Uma por loja do Nitrous. Você autoriza no site do Mercado Livre."}, {"coin", "Sem custo extra", "As tarifas são as do próprio Mercado Livre."}},
		Onde:       []IntegOnde{{"Vendas online › Canais conectados", "globe"}, {"Vendas online › Anúncios e Pedidos", "cart"}},
		PermOrigem: "canais.configurar", PermVerOrigem: "canais.ver", RotaConfig: "/canais", RotuloConfig: "Canais conectados", ProvedorCanal: "ml"},
	{ID: "magalu", Nome: "Magalu", Monograma: "MG", Categoria: "E-commerce", Situacao: EstDisponivel, Fonte: FonteCanais, Auth: AuthOAuth,
		Descricao:  "Anúncios (SKUs), estoque, preço, pedidos e nota fiscal do Magalu Marketplace dentro do Nitrous.",
		Faz:        []string{"Importa os pedidos do Magalu como pedidos do Nitrous, com o intermediador na NF-e", "Mantém estoque e preço dos SKUs atualizados nos dois sentidos", "Envia a NF-e da entrega ao Magalu e acompanha os avisos (webhooks) do marketplace"},
		Precisa:    []IntegRequisito{{"user", "Conta de vendedor no Magalu Marketplace (ID Magalu)", "Uma por loja do Nitrous. Você autoriza no ID Magalu e escolhe a loja."}, {"coin", "Sem custo extra", "As tarifas são as do próprio Magalu."}},
		Onde:       []IntegOnde{{"Vendas online › Canais conectados", "globe"}, {"Vendas online › Anúncios e Pedidos", "cart"}},
		PermOrigem: "canais.configurar", PermVerOrigem: "canais.ver", RotaConfig: "/canais", RotuloConfig: "Canais conectados", ProvedorCanal: "magalu", ExigeCredenciais: true},
	{ID: "inter", Nome: "Banco Inter", Monograma: "BI", Categoria: "Financeiro", Situacao: EstDisponivel, Fonte: FonteBancos, Auth: AuthCert,
		Descricao:  "Boleto com Pix, Pix cobrança e extrato do Inter, com baixa automática.",
		Faz:        []string{"Emite boleto com Pix e Pix cobrança pelo Financeiro", "Registra a baixa automaticamente quando o cliente paga (após conferência no banco)", "Importa o extrato do banco para a conciliação"},
		Precisa:    []IntegRequisito{{"key", "Integração criada no Inter", "No internet banking PJ: Soluções para sua empresa › Nova integração."}, {"shield", "Certificado e chave privada", "Baixados do portal do Inter. São armazenados cifrados; o certificado tem validade."}, {"coin", "Sem custo extra do Nitrous", "As tarifas são as do seu contrato com o Inter."}},
		Onde:       []IntegOnde{{"Financeiro › Contas bancárias › Inter", "bank"}, {"Financeiro › Boletos e Pix", "receipt"}},
		PermOrigem: "financeiro.bancos.api.configurar", PermVerOrigem: "financeiro.bancos.api.ver", RotaConfig: "/financeiro/auxiliares", RotuloConfig: "a conta bancária", BancoCodigo: "077"},
	{ID: "mp", Nome: "Mercado Pago", Monograma: "MP", Categoria: "Financeiro", Selos: []string{"Novidade", "Em alta"}, Situacao: EstDisponivel, Fonte: FonteGenerica, Auth: AuthOAuth,
		Descricao: "Link de pagamento com Pix e cartão, repasses do Mercado Livre e maquininha Point conciliados.",
		Faz:       []string{"Link de pagamento (Pix e cartão) na venda e na conta a receber, em página do próprio Mercado Pago", "Repasses do Mercado Livre: o relatório do Mercado Pago entra na conciliação", "Maquininha Point: vendas conciliadas com as contas a receber"},
		Precisa:   []IntegRequisito{{"user", "Conta Mercado Pago da empresa (CNPJ)", "Você autoriza no site do Mercado Pago, sem colar chaves."}, {"coin", "Taxas do Mercado Pago", "Cobradas por eles em cada pagamento. O Nitrous não cobra taxas adicionais."}, {"shield", "Nenhum dado de cartão passa pelo Nitrous", "O cliente paga na página do Mercado Pago."}},
		Onde:      []IntegOnde{{"Vendas › Pedido › Enviar link de pagamento", "link"}, {"Financeiro › Contas a receber", "cash"}, {"Financeiro › Conciliação › Repasses", "refresh"}}},
	{ID: "me", Nome: "Melhor Envio", Monograma: "ME", Categoria: "Logística", Selos: []string{"Novidade"}, Situacao: EstDisponivel, Fonte: FonteGenerica, Auth: AuthOAuth,
		Descricao: "Cotação de frete e etiquetas dos Correios e transportadoras, nos pedidos e nas entregas.",
		Faz:       []string{"Cota o frete na venda e nas entregas, com preço e prazo dos Correios e transportadoras", "Compra a etiqueta e imprime sem sair do Nitrous", "Acompanha a postagem e a entrega e avisa o pedido"},
		Precisa:   []IntegRequisito{{"user", "Conta Melhor Envio", "Você autoriza no site do Melhor Envio. Escolha Sandbox para testar sem custo."}, {"coin", "Saldo na carteira do Melhor Envio", "A etiqueta é paga com o saldo da sua conta no Melhor Envio. O Nitrous não movimenta o seu dinheiro."}, {"doc", "Nota fiscal ou declaração de conteúdo", "Exigida na postagem; o Nitrous usa a NF-e do pedido."}},
		Onde:      []IntegOnde{{"Vendas › Pedido › Calcular frete", "truck"}, {"Entregas › Etiquetas", "print"}, {"Vendas online › Pedidos dos canais › Etiqueta", "globe"}}},
	{ID: "correios", Nome: "Correios", Monograma: "CO", Categoria: "Logística", Selos: []string{"Novidade"}, Situacao: EstDisponivel, Fonte: FonteGenerica, Auth: AuthChaves,
		Descricao: "Cotação de preço e prazo (PAC, SEDEX e serviços do contrato) com o seu contrato dos Correios, ao lado do Melhor Envio.",
		Custo:     "Sem custo do Nitrous; o preço é o do seu contrato com os Correios",
		Faz:       []string{"Cota o frete na venda e no orçamento com a tabela do seu contrato, por CEP, peso e medidas", "Mostra o preço e o prazo dos Correios junto com o das outras transportadoras, do mais barato ao mais caro", "Você escolhe quais serviços cotar (PAC, SEDEX e os do contrato)"},
		Precisa:   []IntegRequisito{{"contract", "Contrato com os Correios e cartão de postagem", "O contrato é da sua empresa. O número do cartão vem do seu representante comercial."}, {"key", "Código de acesso à API", "Gerado no portal CWS dos Correios (cws.correios.com.br), com os serviços API Preços e API Prazos. Vale até 180 dias."}, {"shield", "Chaves cifradas", "O Nitrous armazena o código de acesso cifrado e nunca o exibe novamente."}},
		Onde:      []IntegOnde{{"Vendas › Pedido › Calcular frete", "truck"}}},
	{ID: "jadlog", Nome: "Jadlog", Monograma: "JD", Categoria: "Logística", Selos: []string{"Novidade"}, Situacao: EstDisponivel, Fonte: FonteGenerica, Auth: AuthChaves,
		Descricao: "Cotação de preço e prazo (.Package, Expresso e as outras modalidades do contrato) com o seu contrato da Jadlog, ao lado do Melhor Envio e dos Correios.",
		Custo:     "Sem custo do Nitrous; o preço é o do seu contrato com a Jadlog",
		Faz:       []string{"Cota o frete na venda e no orçamento com a tabela do seu contrato, por CEP, peso e valor declarado", "Mostra o preço e o prazo da Jadlog junto com o das outras transportadoras, do mais barato ao mais caro", "Você escolhe quais modalidades cotar (.Package, Expresso, Rodoviário…)"},
		Precisa:   []IntegRequisito{{"contract", "Contrato com a Jadlog", "O contrato é da sua empresa. Solicite à franquia Jadlog que atende a sua empresa os dados de acesso da integração."}, {"key", "Token da API", "Fornecido pela Jadlog, junto com o CNPJ do contrato (e a conta corrente, se você for correntista)."}, {"shield", "Chaves cifradas", "O Nitrous armazena o token cifrado e nunca o exibe novamente."}},
		Onde:      []IntegOnde{{"Vendas › Pedido › Calcular frete", "truck"}}},
	// WhatsApp oficial (Meta): segundo transporte do WhatsApp, ao lado do QR (Evolution). Só conecta quando o servidor o liga (NITROUS_WHATSAPP_OFICIAL).
	{ID: "whatsapp_oficial", Nome: "WhatsApp oficial (Meta)", Monograma: "WA", Categoria: "Vendas", Selos: []string{"Novidade"}, Situacao: EstDisponivel, Fonte: FonteGenerica, Auth: AuthChaves,
		Descricao:  "Envie e receba o WhatsApp da empresa pela API oficial da Meta (WhatsApp Business Cloud API): sem QR code, sem risco de bloqueio do número e com modelos aprovados.",
		Custo:      "As conversas são cobradas pela Meta, por categoria (serviço, utilidade, marketing e autenticação)",
		Faz:        []string{"Responde ao cliente com texto livre durante 24 h depois da última mensagem dele (conversa de serviço)", "Fora das 24 h, envia modelos aprovados pela Meta (pedido, orçamento, cobrança) com as variáveis preenchidas", "Envia pedidos e boletos em PDF e mostra «entregue» e «lida» na fila de envio"},
		Precisa:    []IntegRequisito{{"user", "Conta Meta Business e número de WhatsApp Business", "O número precisa estar registrado na Cloud API. A Meta cria o aplicativo e o usuário do sistema."}, {"key", "Token de acesso e segredo do aplicativo", "O token permanente vem de um usuário do sistema na Meta; o segredo, das configurações básicas do aplicativo. São armazenados cifrados."}, {"coin", "Cobrança da Meta por conversa", "O Nitrous não cobra taxas adicionais e registra a categoria de cada mensagem para você acompanhar o custo."}},
		Onde:       []IntegOnde{{"Configurações › Canais de mensagem › Provedor", "chat"}, {"Conversas", "chat"}},
		PermOrigem: "config.canais", RotaConfig: "/configuracoes/canais-mensagem", RotuloConfig: "os Canais de mensagem"},
	{ID: "gmail", Nome: "Gmail", Monograma: "GM", Categoria: "Gestão", Selos: []string{"Novidade"}, Situacao: EstDisponivel, Fonte: FonteGenerica, Auth: AuthOAuth,
		Descricao:  "Envie os e-mails do Nitrous (boletos, orçamentos, notas, cobranças e avisos) pela conta Gmail ou Google Workspace da sua loja.",
		Faz:        []string{"Boletos, orçamentos, notas e cobranças são enviados pelo seu endereço e ficam na sua caixa de enviados", "Somente envio: o Nitrous nunca lê, exclui nem acessa a sua caixa de entrada", "Se o Gmail falhar, o Nitrous avisa você no sino e não altera o servidor automaticamente"},
		Precisa:    []IntegRequisito{{"user", "Conta Gmail ou Google Workspace", "Você autoriza no site do Google. A permissão solicitada é apenas a de enviar e-mails."}, {"coin", "Sem custo extra", "O Gmail limita os envios: cerca de 500 por dia em conta pessoal e 2.000 no Google Workspace."}, {"shield", "Sem acesso de leitura", "O Nitrous não solicita permissão para ler e-mails. Você pode revogar o acesso a qualquer momento na sua conta Google."}},
		Onde:       []IntegOnde{{"Configurações › E-mails › Enviar e-mails por", "mail"}},
		PermOrigem: "config.email", RotaConfig: "/configuracoes/emails", RotuloConfig: "E-mails"},
	{ID: "outlook", Nome: "Outlook", Monograma: "OL", Categoria: "Gestão", Selos: []string{"Novidade"}, Situacao: EstDisponivel, Fonte: FonteGenerica, Auth: AuthOAuth,
		Descricao:  "Envie os e-mails do Nitrous (boletos, orçamentos, notas, cobranças e avisos) pela conta Outlook ou Microsoft 365 da sua loja.",
		Faz:        []string{"Boletos, orçamentos, notas e cobranças são enviados pelo seu endereço e ficam na sua caixa de enviados", "Somente envio: o Nitrous nunca lê, exclui nem acessa a sua caixa de entrada", "Se o Outlook falhar, o Nitrous avisa você no sino e não altera o servidor automaticamente"},
		Precisa:    []IntegRequisito{{"user", "Conta Outlook ou Microsoft 365", "Você autoriza no site da Microsoft. A permissão solicitada é apenas a de enviar e-mails (Mail.Send)."}, {"coin", "Sem custo extra", "A Microsoft limita os envios da caixa (cerca de 30 por minuto e 10.000 por dia no Microsoft 365)."}, {"shield", "Sem acesso de leitura", "O Nitrous não solicita permissão para ler e-mails. Anexos somam no máximo 3 MB por e-mail neste canal."}},
		Onde:       []IntegOnde{{"Configurações › E-mails › Enviar e-mails por", "mail"}},
		PermOrigem: "config.email", RotaConfig: "/configuracoes/emails", RotuloConfig: "E-mails"},
	{ID: "google_agenda", Nome: "Google Agenda e Planilhas", Monograma: "GA", Categoria: "Gestão", Selos: []string{"Novidade"}, Situacao: EstDisponivel, Fonte: FonteGenerica, Auth: AuthOAuth, Pessoal: true,
		Descricao:  "A sua agenda do Nitrous aparece no Google Agenda, os compromissos marcados no Google aparecem como «Ocupado» e um relatório agendado pode ser entregue numa planilha do Google.",
		Faz:        []string{"Cria o calendário «Nitrous» na sua conta Google e mantém os seus compromissos, tarefas, lembretes e retornos nele", "Os compromissos do Google aparecem na agenda do Nitrous apenas como «Ocupado»: somente o horário, sem título, convidados nem descrição", "Um relatório agendado, além do e-mail, atualiza uma planilha do Google criada pelo Nitrous"},
		Precisa:    []IntegRequisito{{"user", "Conta Google (Gmail ou Workspace)", "Cada pessoa conecta a própria conta, no site do Google. O calendário e as planilhas ficam nela."}, {"shield", "Permissões mínimas", "O Nitrous acessa apenas o calendário e as planilhas que ele mesmo criou, e apenas o livre/ocupado do seu calendário principal. Nunca lê e-mail, arquivos nem contatos."}, {"coin", "Sem custo extra", "Você pode revogar o acesso a qualquer momento, na sua conta Google ou aqui."}},
		Onde:       []IntegOnde{{"Agenda › Google Agenda", "calendar"}, {"Relatórios › Agendados › Enviar também para uma planilha", "table"}},
		RotaConfig: "/agenda", RotuloConfig: "a Agenda"},
	{ID: "outlook_agenda", Nome: "Outlook Agenda", Monograma: "OA", Categoria: "Gestão", Selos: []string{"Novidade"}, Situacao: EstDisponivel, Fonte: FonteGenerica, Auth: AuthOAuth, Pessoal: true,
		Descricao:  "A sua agenda do Nitrous aparece no calendário do Outlook ou Microsoft 365 e os compromissos marcados no Outlook aparecem como «Ocupado».",
		Faz:        []string{"Cria o calendário «Nitrous» na sua conta Microsoft e mantém os seus compromissos, tarefas, lembretes e retornos nele", "Os compromissos do Outlook aparecem na agenda do Nitrous apenas como «Ocupado»: somente o horário, sem título, convidados nem descrição", "Funciona no lugar do Google Agenda: cada pessoa conecta um dos dois"},
		Precisa:    []IntegRequisito{{"user", "Conta Outlook ou Microsoft 365", "Cada pessoa conecta a própria conta, no site da Microsoft. O calendário fica nela."}, {"shield", "Permissão do calendário", "A Microsoft só oferece a permissão «Calendars.ReadWrite». O Nitrous altera apenas o calendário «Nitrous» que ele cria e, do seu calendário principal, lê apenas o horário e se está ocupado. Nunca lê e-mail, arquivos nem contatos."}, {"coin", "Sem custo extra", "Você pode revogar o acesso a qualquer momento, na sua conta Microsoft ou aqui."}},
		Onde:       []IntegOnde{{"Agenda › Outlook", "calendar"}},
		RotaConfig: "/agenda", RotuloConfig: "a Agenda"},
	{ID: "serasa", Nome: "Serasa", Monograma: "SE", Categoria: "Gestão", Selos: []string{"Novidade"}, Situacao: EstContrato, Fonte: FonteGenerica, Auth: AuthContrato,
		Descricao: "Consulte o score e o risco do cliente no momento da venda a prazo e sugira o limite de crédito.",
		Custo:     "Cobrança por consulta, pela Serasa (contrato da própria empresa)",
		Faz:       []string{"Mostra o score e o risco do cliente na venda a prazo e no cadastro", "Sugere o limite de crédito e avisa quando a venda excede o limite", "Registra o responsável, a data e a finalidade de cada consulta (exigência da LGPD)"},
		Precisa:   []IntegRequisito{{"contract", "Contrato com a Serasa Experian", "O contrato é da sua empresa. Pelo site da Serasa Experian, fale com o comercial."}, {"key", "Credenciais da API", "Fornecidas pela Serasa após o contrato. São armazenadas cifradas."}, {"coin", "Cobrança por consulta", "Cada consulta é cobrada pela Serasa. O Nitrous mostra o total consultado no mês e permite limitar as consultas."}, {"shield", "Finalidade legítima (LGPD)", "Consulte apenas quem solicitou crédito."}},
		Onde:      []IntegOnde{{"Vendas › Pedido › Consultar crédito", "shield"}, {"Cadastros › Clientes › Crédito e extras", "users"}}},
	// CON-06: automação aberta. O estado vem dos webhooks criados pela plataforma (webhooks.origem); o envio é o motor de webhooks.
	automacao("zapier", "Zapier", "ZP", "Zapier", "zapier", "Dispare Zaps quando uma venda, um cliente, uma nota ou uma conta mudar no Nitrous."),
	automacao("make", "Make", "MK", "Make", "make", "Dispare cenários do Make quando algo acontecer no Nitrous (venda criada, estoque baixo, conta vencida…)."),
	automacao("n8n", "n8n", "N8", "n8n", "n8n", "Use o nó do Nitrous no n8n para começar fluxos a partir de eventos do ERP, na nuvem ou no seu servidor."),
	{ID: "nuvem", Nome: "Nuvemshop", Monograma: "NS", Categoria: "E-commerce", Situacao: EstDisponivel, Fonte: FonteCanais, Auth: AuthOAuth,
		Descricao:  "Pedidos, produtos e estoque da sua loja Nuvemshop sincronizados com o Nitrous.",
		Faz:        []string{"Importa os pedidos da Nuvemshop como pedidos do Nitrous", "Mantém estoque e preço dos produtos atualizados nos dois sentidos", "Usa as mesmas telas de Vendas online (contas, anúncios e pedidos)"},
		Precisa:    []IntegRequisito{{"user", "Loja na Nuvemshop", "Uma por loja do Nitrous. Você instala o aplicativo na loja e autoriza."}, {"coin", "Sem custo extra do Nitrous", "Planos e tarifas são os da Nuvemshop."}},
		Onde:       []IntegOnde{{"Vendas online › Canais conectados", "globe"}, {"Vendas online › Anúncios e Pedidos", "cart"}},
		PermOrigem: "canais.configurar", PermVerOrigem: "canais.ver", RotaConfig: "/canais", RotuloConfig: "Canais conectados", ProvedorCanal: "nuvemshop", ExigeCredenciais: true},
	{ID: "shopify", Nome: "Shopify", Monograma: "SY", Categoria: "E-commerce", Situacao: EstDisponivel, Fonte: FonteCanais, Auth: AuthOAuth,
		Descricao:  "Pedidos, produtos, estoque e preço da sua loja Shopify sincronizados com o Nitrous.",
		Faz:        []string{"Importa os pedidos da Shopify como pedidos do Nitrous", "Mantém estoque e preço dos produtos atualizados nos dois sentidos", "Usa as mesmas telas de Vendas online (contas, anúncios e pedidos)"},
		Precisa:    []IntegRequisito{{"user", "Loja na Shopify", "Você informa o endereço da loja (minha-loja.myshopify.com), instala o aplicativo e autoriza."}, {"coin", "Sem custo extra do Nitrous", "Planos e tarifas são os da Shopify."}},
		Onde:       []IntegOnde{{"Vendas online › Canais conectados", "globe"}, {"Vendas online › Anúncios e Pedidos", "cart"}},
		PermOrigem: "canais.configurar", PermVerOrigem: "canais.ver", RotaConfig: "/canais", RotuloConfig: "Canais conectados", ProvedorCanal: "shopify", ExigeCredenciais: true},
	{ID: "tray", Nome: "Tray", Monograma: "TY", Categoria: "E-commerce", Situacao: EstDisponivel, Fonte: FonteCanais, Auth: AuthOAuth,
		Descricao:  "Pedidos, produtos, estoque e preço da sua loja Tray sincronizados com o Nitrous.",
		Faz:        []string{"Importa os pedidos da Tray como pedidos do Nitrous", "Mantém estoque e preço dos produtos atualizados nos dois sentidos", "Usa as mesmas telas de Vendas online (contas, anúncios e pedidos)"},
		Precisa:    []IntegRequisito{{"user", "Loja na Tray", "Você informa o endereço da loja (www.minhaloja.com.br), instala o aplicativo e autoriza."}, {"coin", "Sem custo extra do Nitrous", "Planos e tarifas são os da Tray."}},
		Onde:       []IntegOnde{{"Vendas online › Canais conectados", "globe"}, {"Vendas online › Anúncios e Pedidos", "cart"}},
		PermOrigem: "canais.configurar", PermVerOrigem: "canais.ver", RotaConfig: "/canais", RotuloConfig: "Canais conectados", ProvedorCanal: "tray", ExigeCredenciais: true},
	{ID: "shopee", Nome: "Shopee", Monograma: "SH", Categoria: "E-commerce", Situacao: EstDisponivel, Fonte: FonteCanais, Auth: AuthOAuth,
		Descricao:  "Pedidos, estoque e preço da Shopee, com as mesmas telas de Vendas online.",
		Faz:        []string{"Importa os pedidos da Shopee como pedidos do Nitrous", "Mantém estoque e preço dos produtos atualizados nos dois sentidos", "Usa as mesmas telas de Vendas online (contas, anúncios e pedidos)"},
		Precisa:    []IntegRequisito{{"user", "Conta de vendedor na Shopee Brasil", "Uma por loja do Nitrous. Você autoriza a loja no portal da Shopee."}, {"coin", "Sem custo extra do Nitrous", "As tarifas são as da própria Shopee."}},
		Onde:       []IntegOnde{{"Vendas online › Canais conectados", "globe"}, {"Vendas online › Anúncios e Pedidos", "cart"}},
		PermOrigem: "canais.configurar", PermVerOrigem: "canais.ver", RotaConfig: "/canais", RotuloConfig: "Canais conectados", ProvedorCanal: "shopee", ExigeCredenciais: true},
	{ID: "stone", Nome: "Stone", Monograma: "ST", Categoria: "Financeiro", Selos: []string{"Novidade"}, Situacao: EstDisponivel, Fonte: FonteGenerica, Auth: AuthChaves,
		Descricao:  "Vendas, taxas e repasses das maquininhas Stone conciliados com o seu financeiro, por arquivo ou pela API de conciliação.",
		Faz:        []string{"Importa o arquivo de conciliação da Stone (ou o busca diariamente pela API), sem duplicidade", "Concilia cada parcela com a conta a receber de cartão e cada repasse com o extrato do banco", "Lança a taxa como despesa e avisa quando ela difere da configurada"},
		Precisa:    []IntegRequisito{{"key", "Chave da API de Conciliação", "No Portal Stone: Perfil › Chaves de Autenticação › Criar chave. Só o titular da conta vê o menu. Sem a chave, importe o arquivo manualmente."}, {"user", "StoneCode do estabelecimento", "O código numérico de afiliação, um por loja."}, {"coin", "Sem custo extra do Nitrous", "As taxas são as do seu contrato com a Stone."}},
		Onde:       []IntegOnde{{"Financeiro › Conciliação de cartões", "cash"}, {"Financeiro › Conciliação", "refresh"}},
		PermOrigem: "financeiro.baixar", RotaConfig: "/financeiro/conciliacao/cartoes", RotuloConfig: "a conciliação de cartões"},
	{ID: "cielo", Nome: "Cielo", Monograma: "CI", Categoria: "Financeiro", Selos: []string{"Novidade"}, Situacao: EstDisponivel, Fonte: FonteArquivo, Auth: AuthNativo,
		Descricao:  "Vendas, taxas e repasses das maquininhas Cielo conciliados com o seu financeiro, pelo Extrato Eletrônico que você baixa no portal da Cielo.",
		Faz:        []string{"Importa o Extrato Eletrônico da Cielo (versão 15, arquivos de vendas e de pagamentos), sem duplicidade", "Concilia cada parcela com a conta a receber de cartão e cada repasse com o extrato do banco", "Lança a taxa como despesa e avisa quando ela difere da configurada"},
		Precisa:    []IntegRequisito{{"doc", "Extrato Eletrônico da Cielo", "No portal da Cielo (área logada): Guia de Vendas e Recebíveis › Recursos › Extrato Eletrônico, na versão 15. Baixe o arquivo de vendas (03) e o de pagamentos (04) e envie na conciliação de cartões."}, {"user", "Número do estabelecimento (EC)", "O código de 10 dígitos da Cielo, um por loja, informado em Configurar na conciliação de cartões."}, {"coin", "Sem custo extra do Nitrous", "As taxas são as do seu contrato com a Cielo. A busca automática depende de credenciais que a Cielo fornece apenas a empresas de conciliação credenciadas; por isso a Cielo é integrada por arquivo."}},
		Onde:       []IntegOnde{{"Financeiro › Conciliação de cartões", "cash"}, {"Financeiro › Conciliação", "refresh"}},
		PermOrigem: "financeiro.baixar", RotaConfig: "/financeiro/conciliacao/cartoes", RotuloConfig: "a conciliação de cartões"},
	{ID: "rede", Nome: "Rede", Monograma: "RE", Categoria: "Financeiro", Selos: []string{"Novidade"}, Situacao: EstDisponivel, Fonte: FonteArquivo, Auth: AuthNativo,
		Descricao:  "Vendas, taxas e repasses das maquininhas Rede (Itaú) conciliados com o seu financeiro, pelo Extrato Eletrônico que você recebe da Rede.",
		Faz:        []string{"Importa o Extrato Eletrônico da Rede (vendas no crédito EEVC, vendas no débito EEVD e financeiro EEFI), sem duplicidade", "Concilia cada parcela com a conta a receber de cartão e cada repasse com o extrato do banco", "Lança a taxa como despesa e avisa quando ela difere da configurada"},
		Precisa:    []IntegRequisito{{"doc", "Extrato Eletrônico da Rede", "A Rede entrega o Extrato Eletrônico por uma VAN homologada (Interchange/GXS, Neogrid, Tivit, Accesstage, Nexxera ou Software Express) ou pelo portal userede.com.br. Solicite os arquivos EEVC (V2.01), EEVD (V1.04) e EEFI (3.01) e envie-os na conciliação de cartões."}, {"user", "Número do estabelecimento (PV)", "O código do ponto de venda da matriz na Rede, um por loja, informado em Configurar na conciliação de cartões."}, {"coin", "Sem custo extra do Nitrous", "As taxas são as do seu contrato com a Rede. Não há API aberta ao lojista; por isso a Rede é integrada por arquivo."}},
		Onde:       []IntegOnde{{"Financeiro › Conciliação de cartões", "cash"}, {"Financeiro › Conciliação", "refresh"}},
		PermOrigem: "financeiro.baixar", RotaConfig: "/financeiro/conciliacao/cartoes", RotuloConfig: "a conciliação de cartões"},
	{ID: "getnet", Nome: "Getnet", Monograma: "GN", Categoria: "Financeiro", Selos: []string{"Novidade"}, Situacao: EstDisponivel, Fonte: FonteArquivo, Auth: AuthNativo,
		Descricao:  "Vendas, taxas, antecipações e repasses das maquininhas Getnet conciliados com o seu financeiro, pelo Extrato Eletrônico que você recebe da Getnet.",
		Faz:        []string{"Importa o Extrato Eletrônico da Getnet (layout V10, arquivo único com vendas e pagamentos), sem duplicidade", "Concilia cada parcela com a conta a receber de cartão e cada repasse, normal ou antecipado, com o extrato do banco", "Lança a taxa e o custo da antecipação como despesa e avisa quando a taxa difere da configurada"},
		Precisa:    []IntegRequisito{{"doc", "Extrato Eletrônico da Getnet", "Solicite o Extrato Eletrônico ao atendimento da Getnet (GTRTEF, 4003 5025 ou gtrtef@getnet.com.br), no layout V10 de 400 posições. Os arquivos chegam na caixa postal da Getnet; baixe e envie na conciliação de cartões."}, {"user", "Código do estabelecimento", "O código de 15 posições do estabelecimento (loja ou matriz) que aparece no cabeçalho do arquivo, um por loja, informado em Configurar na conciliação de cartões."}, {"coin", "Sem custo extra do Nitrous", "As taxas são as do seu contrato com a Getnet. Não há API aberta ao lojista; por isso a Getnet é integrada por arquivo."}},
		Onde:       []IntegOnde{{"Financeiro › Conciliação de cartões", "cash"}, {"Financeiro › Conciliação", "refresh"}},
		PermOrigem: "financeiro.baixar", RotaConfig: "/financeiro/conciliacao/cartoes", RotuloConfig: "a conciliação de cartões"},
	{ID: "pagseguro", Nome: "PagSeguro", Monograma: "PS", Categoria: "Financeiro", Selos: []string{"Novidade"}, Situacao: EstDisponivel, Fonte: FonteArquivo, Auth: AuthNativo,
		Descricao:  "Vendas, taxas e repasses das maquininhas e do link de pagamento PagSeguro (PagBank) conciliados com o seu financeiro, pelo Extrato Eletrônico (EDI) que você baixa do PagBank.",
		Faz:        []string{"Importa o Extrato Eletrônico EDI do PagBank (movimento transacional, financeiro e de cashout, em JSON), sem duplicidade", "Concilia cada parcela com a conta a receber de cartão e cada repasse com o extrato do banco", "Lança a taxa (inclusive a da antecipação) como despesa e avisa quando ela difere da configurada"},
		Precisa:    []IntegRequisito{{"doc", "Extrato Eletrônico EDI do PagBank", "O PagBank entrega o EDI só pela API (edi.api.pagbank.com.br, versão 3.01), com o número do estabelecimento e o token do EDI, solicitados no portal do PagBank. Salve a resposta JSON de cada dia (transacional, financeiro e cashouts) e envie na conciliação de cartões."}, {"user", "Número do estabelecimento", "O código do vendedor no PagBank, um por loja, informado em Configurar na conciliação de cartões."}, {"coin", "Sem custo extra do Nitrous", "As taxas são as do seu contrato com o PagBank. O Nitrous não armazena o token do EDI; por isso o PagSeguro é integrado por arquivo."}},
		Onde:       []IntegOnde{{"Financeiro › Conciliação de cartões", "cash"}, {"Financeiro › Conciliação", "refresh"}},
		PermOrigem: "financeiro.baixar", RotaConfig: "/financeiro/conciliacao/cartoes", RotuloConfig: "a conciliação de cartões"},
	{ID: "mdfe", Nome: "MDF-e", Monograma: "MD", Categoria: "Logística", Selos: []string{"Fiscal do Nitrous"}, Situacao: EstDisponivel, Fonte: FonteNativo, Auth: AuthNativo, Fase: "Nativo do Fiscal",
		Descricao:  "Manifesto eletrônico das cargas e entregas, emitido pelo próprio Nitrous na SEFAZ.",
		RotaConfig: "/fiscal/mdfe", RotuloConfig: "o MDF-e"},
	{ID: "c6", Nome: "C6 Bank", Monograma: "C6", Categoria: "Financeiro", Situacao: EstDisponivel, Fonte: FonteBancos, Auth: AuthCert,
		Descricao:  "Boleto registrado com Pix e Pix recebidos do C6 Bank pela API do banco, com baixa automática.",
		Faz:        []string{"Emite boleto registrado com o QR Pix no mesmo título pelo Financeiro", "Registra a baixa automaticamente quando o cliente paga (após conferência do título no banco)", "Importa os Pix recebidos para a conciliação"},
		Precisa:    []IntegRequisito{{"key", "Aplicação no portal do desenvolvedor do C6", "Em developers.c6bank.com.br: client_id e client_secret da aplicação, com as APIs de boleto e Pix habilitadas."}, {"shield", "Certificado e chave privada", "Certificado da integração (mTLS), que o C6 exige. São armazenados cifrados; o certificado tem validade."}, {"coin", "Sem custo extra do Nitrous", "As tarifas são as do seu contrato com o C6."}},
		Onde:       []IntegOnde{{"Financeiro › Contas bancárias › C6 Bank", "bank"}, {"Financeiro › Boletos e Pix", "receipt"}},
		PermOrigem: "financeiro.bancos.api.configurar", PermVerOrigem: "financeiro.bancos.api.ver", RotaConfig: "/financeiro/auxiliares", RotuloConfig: "a conta bancária", BancoCodigo: "336"},
	{ID: "itau", Nome: "Itaú", Monograma: "IT", Categoria: "Financeiro", Situacao: EstDisponivel, Fonte: FonteBancos, Auth: AuthCert,
		Descricao:  "Boleto com Pix (bolecode) e Pix recebidos do Itaú pela API do banco, com baixa automática.",
		Faz:        []string{"Emite boleto com Pix (bolecode) pelo Financeiro", "Registra a baixa automaticamente quando o cliente paga (após conferência do título no banco)", "Importa os Pix recebidos para a conciliação"},
		Precisa:    []IntegRequisito{{"key", "Aplicação no portal do desenvolvedor do Itaú", "Em devportal.itau.com.br: client_id e client_secret da aplicação, com Cash Management (cobrança) e Pix Recebimentos habilitados."}, {"doc", "Agência, conta e carteira de cobrança", "A agência e a conta (com o dígito) são as da conta bancária; a carteira vem do seu contrato de cobrança com o Itaú."}, {"shield", "Certificado e chave privada", "Certificado da integração (mTLS), que o Itaú exige. São armazenados cifrados; o certificado tem validade."}, {"coin", "Sem custo extra do Nitrous", "As tarifas são as do seu contrato com o Itaú."}},
		Onde:       []IntegOnde{{"Financeiro › Contas bancárias › Itaú", "bank"}, {"Financeiro › Boletos e Pix", "receipt"}},
		PermOrigem: "financeiro.bancos.api.configurar", PermVerOrigem: "financeiro.bancos.api.ver", RotaConfig: "/financeiro/auxiliares", RotuloConfig: "a conta bancária", BancoCodigo: "341"},
	{ID: "bb", Nome: "Banco do Brasil", Monograma: "BB", Categoria: "Financeiro", Situacao: EstDisponivel, Fonte: FonteBancos, Auth: AuthCert,
		Descricao:  "Boleto registrado com Pix, Pix cobrança e Pix recebidos do Banco do Brasil, com baixa automática.",
		Faz:        []string{"Emite boleto registrado (com Pix) e Pix cobrança pelo Financeiro", "Registra a baixa automaticamente quando o cliente paga (após conferência no banco)", "Importa os Pix recebidos para a conciliação"},
		Precisa:    []IntegRequisito{{"key", "Aplicação no portal do desenvolvedor do BB", "Em developers.bb.com.br: client_id, client_secret e a chave de aplicação (gw-dev-app-key)."}, {"doc", "Convênio de cobrança", "Convênio (7 dígitos), carteira e variação da carteira, do seu contrato de cobrança com o BB."}, {"shield", "Certificado e chave privada", "Exigidos pelo Pix do BB. São armazenados cifrados; o certificado tem validade."}, {"coin", "Sem custo extra do Nitrous", "As tarifas são as do seu contrato com o BB."}},
		Onde:       []IntegOnde{{"Financeiro › Contas bancárias › Banco do Brasil", "bank"}, {"Financeiro › Boletos e Pix", "receipt"}},
		PermOrigem: "financeiro.bancos.api.configurar", PermVerOrigem: "financeiro.bancos.api.ver", RotaConfig: "/financeiro/auxiliares", RotuloConfig: "a conta bancária", BancoCodigo: "001"},
	{ID: "sicoob", Nome: "Sicoob", Monograma: "SC", Categoria: "Financeiro", Situacao: EstDisponivel, Fonte: FonteBancos, Auth: AuthCert,
		Descricao:  "Boleto registrado com Pix, Pix cobrança e extrato da conta no Sicoob, com baixa automática.",
		Faz:        []string{"Emite boleto registrado (com Pix) e Pix cobrança pelo Financeiro", "Registra a baixa automaticamente quando o cliente paga (após conferência no banco)", "Importa o extrato da conta para a conciliação"},
		Precisa:    []IntegRequisito{{"key", "Aplicação no portal do desenvolvedor do Sicoob", "Em developers.sicoob.com.br: o client_id da aplicação, com as APIs de cobrança, Pix e conta corrente habilitadas."}, {"doc", "Contrato de cobrança", "Número do cliente de cobrança e modalidade, do contrato com a sua cooperativa; a cooperativa e a conta são as da conta bancária."}, {"shield", "Certificado e chave privada", "Certificado da integração (mTLS), que o Sicoob exige. São armazenados cifrados; o certificado tem validade."}, {"coin", "Sem custo extra do Nitrous", "As tarifas são as do seu contrato com a cooperativa."}},
		Onde:       []IntegOnde{{"Financeiro › Contas bancárias › Sicoob", "bank"}, {"Financeiro › Boletos e Pix", "receipt"}},
		PermOrigem: "financeiro.bancos.api.configurar", PermVerOrigem: "financeiro.bancos.api.ver", RotaConfig: "/financeiro/auxiliares", RotuloConfig: "a conta bancária", BancoCodigo: "756"},
	{ID: "bradesco", Nome: "Bradesco", Monograma: "BR", Categoria: "Financeiro", Situacao: EstDisponivel, Fonte: FonteBancos, Auth: AuthCert,
		Descricao:  "Boleto registrado com Pix no Bradesco, com consulta e baixa automática. Desativado por padrão até você conferir o contrato com o banco.",
		Faz:        []string{"Emite boleto registrado com Pix (QR no mesmo título) pelo Financeiro", "Registra a baixa automaticamente quando o cliente paga (após conferência do título no banco)", "Cancela o título no banco"},
		Precisa:    []IntegRequisito{{"key", "Aplicação no portal de APIs do Bradesco", "Em developers.bradesco.com.br: client_id e client_secret da aplicação, com a API de cobrança registrada habilitada."}, {"doc", "Contrato de cobrança com QR code", "CNPJ do beneficiário e produto (carteira) do contrato; a agência e a conta (sem o dígito) são as da conta bancária."}, {"shield", "Certificado e chave privada", "Certificado da integração (mTLS), que o Bradesco exige. São armazenados cifrados; o certificado tem validade."}, {"coin", "Sem custo extra do Nitrous", "As tarifas são as do seu contrato com o Bradesco."}},
		Onde:       []IntegOnde{{"Financeiro › Contas bancárias › Bradesco", "bank"}, {"Financeiro › Boletos e Pix", "receipt"}},
		PermOrigem: "financeiro.bancos.api.configurar", PermVerOrigem: "financeiro.bancos.api.ver", RotaConfig: "/financeiro/auxiliares", RotuloConfig: "a conta bancária", BancoCodigo: "237"},
	{ID: "sicredi", Nome: "Sicredi", Monograma: "SI", Categoria: "Financeiro", Situacao: EstDisponivel, Fonte: FonteBancos, Auth: AuthChaves,
		Descricao:  "Boleto registrado com Pix no Sicredi, com consulta e baixa automática. Desativado por padrão até você conferir o contrato com a cooperativa.",
		Faz:        []string{"Emite boleto registrado com Pix (QR no mesmo título) pelo Financeiro", "Registra a baixa automaticamente quando o cliente paga (após conferência do título no banco)", "Cancela o título no banco"},
		Precisa:    []IntegRequisito{{"key", "Aplicação no portal do desenvolvedor do Sicredi", "Em developers.sicredi.com.br: a chave da aplicação (x-api-key) de cada ambiente, liberada por chamado de suporte."}, {"doc", "Cobrança na modalidade API", "Código do beneficiário (5 dígitos) e posto, do contrato com a sua cooperativa, e o código de acesso gerado no Internet Banking (Cobrança › Código de Acesso); a cooperativa é a da conta bancária. O boleto com Pix exige a modalidade híbrida habilitada."}, {"coin", "Sem custo extra do Nitrous", "As tarifas são as do seu contrato com a cooperativa."}},
		Onde:       []IntegOnde{{"Financeiro › Contas bancárias › Sicredi", "bank"}, {"Financeiro › Boletos e Pix", "receipt"}},
		PermOrigem: "financeiro.bancos.api.configurar", PermVerOrigem: "financeiro.bancos.api.ver", RotaConfig: "/financeiro/auxiliares", RotuloConfig: "a conta bancária", BancoCodigo: "748"},
	{ID: "amz", Nome: "Amazon", Monograma: "AZ", Categoria: "E-commerce", Situacao: EstDisponivel, Fonte: FonteCanais, Auth: AuthOAuth,
		Descricao:  "Anúncios (SKUs), estoque, preço, pedidos e nota fiscal da Amazon Brasil dentro do Nitrous.",
		Faz:        []string{"Importa os pedidos da Amazon como pedidos do Nitrous, com o intermediador na NF-e", "Mantém estoque e preço dos SKUs atualizados nos dois sentidos", "Envia a NF-e da entrega à Amazon quando ela solicita a nota"},
		Precisa:    []IntegRequisito{{"user", "Conta de vendedor na Amazon Brasil (Seller Central)", "Uma por loja do Nitrous. Você autoriza na Seller Central da Amazon."}, {"coin", "Sem custo extra", "As tarifas são as da própria Amazon."}},
		Onde:       []IntegOnde{{"Vendas online › Canais conectados", "globe"}, {"Vendas online › Anúncios e Pedidos", "cart"}},
		PermOrigem: "canais.configurar", PermVerOrigem: "canais.ver", RotaConfig: "/canais", RotuloConfig: "Canais conectados", ProvedorCanal: "amazon", ExigeCredenciais: true},
}

// automacao monta o cartão de uma plataforma de automação: mesma lista de gatilhos e mesmos passos, só muda o nome e onde colar.
func automacao(id, nome, mono, plataforma, pasta, descricao string) metadado {
	var passoApp IntegPasso
	switch id {
	case "zapier":
		passoApp = IntegPasso{"Adicione o app Nitrous ERP no Zapier", "No Zapier, crie um Zap e escolha o app «Nitrous ERP» como gatilho. A definição do app está em integracoes/zapier do repositório (publicação no catálogo do Zapier é feita à parte)."}
	case "make":
		passoApp = IntegPasso{"Adicione o app Nitrous ERP no Make", "No Make, crie um cenário e use o módulo «Watch Events» do app Nitrous ERP. A definição do app está em integracoes/make do repositório."}
	default:
		passoApp = IntegPasso{"Instale o nó Nitrous no n8n", "No n8n, instale o pacote da comunidade «n8n-nodes-nitrous» (pasta integracoes/n8n do repositório) e use o gatilho «Nitrous Trigger» no fluxo."}
	}
	return metadado{ID: id, Nome: nome, Monograma: mono, Categoria: "Automação", Selos: []string{"Novidade"}, Situacao: EstDisponivel, Fonte: FonteAutomacao, Auth: AuthChaves,
		Descricao: descricao,
		Faz: []string{"Gatilhos prontos: venda criada, orçamento criado ou com nova situação, cliente criado, estoque baixo, conta vencida, nota autorizada e mais",
			"Cada gatilho traz um exemplo para você mapear os campos na " + plataforma + ", e o botão «Enviar exemplo» testa o fluxo sem aguardar um evento real",
			"Usa os webhooks do Nitrous: envio assinado, reenvio em caso de falha e histórico das entregas"},
		Precisa: []IntegRequisito{{"key", "Uma chave de API com acesso «Automação»", "Criada em Configurações › Chaves de API. Ela assina apenas os eventos que você escolher: a plataforma recebe os dados desses eventos (por exemplo, os da venda criada), e a chave não dá acesso a mais nada no ERP."}, {"user", "Conta na " + plataforma, "O plano da " + plataforma + " é o seu; o Nitrous não cobra taxas adicionais."}},
		Onde:    []IntegOnde{{"Configurações › Webhooks", "link"}, {"Configurações › Chaves de API", "key"}},
		Guia: []IntegPasso{
			{"Crie a chave de API", "Em Configurações › Chaves de API, crie uma chave marcando «Automação». Copie a chave (nk_…): ela aparece uma única vez."},
			passoApp,
			{"Conecte com a chave", "Quando a " + plataforma + " pedir a conta, informe o endereço do seu Nitrous e a chave. Os gatilhos aparecem prontos para escolher."},
			{"Escolha o gatilho e mapeie os campos", "Escolha o evento (por exemplo «Venda criada»). A " + plataforma + " mostra um exemplo da carga para vincular os campos aos próximos passos."},
			{"Teste e ativação", "Volte aqui e use «Enviar exemplo» na assinatura criada para testar o fluxo. Depois ative o fluxo na " + plataforma + "."},
		},
		PermOrigem: "config.webhooks", PermVerOrigem: "config.webhooks", RotaConfig: "/configuracoes/chaves-api", RotuloConfig: "as Chaves de API"}
}

func metadadoDe(id string) (metadado, bool) {
	for _, m := range catalogo {
		if m.ID == id {
			return m, true
		}
	}
	return metadado{}, false
}

var rotuloEstado = map[string]string{
	EstConectada: "Conectada", EstDisponivel: "Disponível", EstErro: "Com erro", EstEmBreve: "Em breve", EstContrato: "Requer contrato",
}

// IDsProvedores são os códigos que o catálogo conhece (da integração e do conector).
func IDsProvedores() []string {
	var out []string
	for _, m := range catalogo {
		out = append(out, m.ID)
		if m.ProvedorCanal != "" && m.ProvedorCanal != m.ID {
			out = append(out, m.ProvedorCanal)
		}
	}
	return out
}

// NomeProvedor é o nome comercial de um provedor do catálogo (pelo id da integração ou do conector), ou vazio.
func NomeProvedor(id string) string {
	for _, m := range catalogo {
		if m.ID == id || m.ProvedorCanal == id {
			return m.Nome
		}
	}
	return ""
}
