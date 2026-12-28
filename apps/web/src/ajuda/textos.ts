// YT-08: textos da ajuda por tela. Mapa estático (padrão de rota → conteúdo), carregado só quando a ajuda abre.
// «$x» casa qualquer trecho do caminho; vale o padrão mais específico (o que casa mais trechos). Sem texto, a gaveta
// mostra os atalhos e o Assistente. Só descreve o que a tela faz hoje: texto novo entra aqui, sem mexer na gaveta.
export type Como = { titulo: string; passos: string[] };
export type Ajuda = { padrao: string; tela: string; texto: string; como?: Como[]; atalhos?: [string, string[]][]; sugestoes?: string[] };

const LISTA: [string, string[]][] = [["Novo", ["N"]], ["Filtrar a lista", ["/"]]];
const SO_N: [string, string[]][] = [["Novo", ["N"]]];
const a = (padrao: string, tela: string, texto: string, como: Como[] = [], extra: Partial<Ajuda> = {}): Ajuda => ({ padrao, tela, texto, como, ...extra });
const c = (titulo: string, ...passos: string[]): Como => ({ titulo, passos });

export const AJUDAS: Ajuda[] = [
  a("/", "Painel", "O Painel reúne os números do período: vendas, financeiro, estoque e cadastros. Altere o período, as lojas e a comparação no topo.", [
    c("Personalizar o painel", "Toque em «Personalizar».", "Arraste, altere o tamanho ou adicione widgets.", "Toque em «Salvar» e informe um nome para o layout."),
    c("Consultar o detalhe de um indicador", "Toque em «Abrir» no canto do widget.", "O relatório de origem abre já com o período."),
  ], { sugestoes: ["Quanto vendi este mês?", "O que está vencido a receber?"] }),
  a("/orcamentos", "Orçamentos", "Propostas para o cliente. Quando ele aceita, o mesmo orçamento é convertido em venda.", [
    c("Criar um orçamento", "Toque em «Novo orçamento».", "Selecione o cliente e adicione os itens.", "Salve e envie ao cliente pelo link."),
    c("Converter em venda", "Abra o orçamento.", "Toque em «Gerar venda»."),
  ], { atalhos: SO_N, sugestoes: ["Quais orçamentos vencem esta semana?"] }),
  a("/vendas", "Vendas", "Todas as vendas do período, com a situação de cada uma. Abra uma venda para imprimir, enviar ao cliente, alterar a situação ou gerar a nota.", [
    c("Registrar uma venda", "Toque em «Nova venda».", "Selecione o cliente, os itens e as parcelas.", "Salve."),
    c("Gerar a nota fiscal", "Na lista, toque em ⋮ na linha da venda e selecione «Gerar NF-e», «Gerar NFC-e» ou «Gerar NFS-e».", "Ou abra a venda e use «Emitir nota» (NF-e) ou «Gerar NFC-e».", "Confira os dados na nota e faça a emissão."),
  ], { atalhos: SO_N, sugestoes: ["Quais vendas estão em aberto há mais de 7 dias?", "Quanto vendi este mês?"] }),
  a("/vendas/devolucoes", "Trocas e devoluções", "Registra os produtos devolvidos ou trocados pelo cliente e a forma de restituição: estorno ou vale-compras.", [c("Registrar uma devolução", "Toque em «Nova devolução» e selecione a venda.", "Marque os itens devolvidos.", "Selecione a forma de restituição e salve.")]),
  a("/vendas/vale-compras", "Vale-compras", "Créditos do cliente, gerados em trocas e devoluções. O saldo abate vendas futuras."),
  a("/vendas/comissoes", "Comissões", "Comissão dos vendedores no período, calculada pelas vendas. Sem a permissão de ver todos, aparece só a sua."),
  a("/vendas/auxiliares", "Configurações de vendas", "Cadastros de apoio: canais de venda, formas de pagamento, situações, motivos de perda, modelos de mensagem e metas."),
  a("/estoque/movimentacoes", "Movimentações de estoque", "Todo o histórico de entradas e saídas, com o saldo após cada movimentação."),
  a("/estoque/lotes", "Lotes e validade", "Lotes dos produtos e os próximos do vencimento.", [], { sugestoes: ["O que vence nos próximos 30 dias?"] }),
  a("/estoque/custos", "Custo por loja", "Custo médio e saldo de cada produto, por loja."),
  a("/estoque/ajustes", "Ajustes de estoque", "Ajuste do saldo (perda, quebra, contagem). Cada ajuste fica registrado com o motivo.", [c("Fazer um ajuste", "Toque em «Novo ajuste».", "Selecione a loja, os produtos e as novas quantidades.", "Informe o motivo e salve.")], { atalhos: [["Salvar", ["Ctrl", "S"]]] }),
  a("/estoque/transferencias", "Transferências", "Move produtos de uma loja para outra. O saldo é baixado na loja de origem e lançado na de destino."),
  a("/estoque/cotacoes", "Cotações", "Solicitação de preços a vários fornecedores e comparação das respostas."),
  a("/estoque/compras-produtos", "Compras de produtos", "Compras de mercadoria. Ao registrar a entrada, o estoque e o custo são atualizados.", [c("Registrar uma compra", "Toque em «Nova compra».", "Selecione o fornecedor e os itens.", "Confira as parcelas e salve.")]),
  a("/estoque/compras-servicos", "Compras de serviços", "Compras de serviços, sem movimento de estoque."),
  a("/estoque/auxiliares", "Configurações de compras", "Cadastros de apoio do estoque, como situações de compra e motivos de perda."),
  a("/financeiro/contas-a-pagar", "Contas a pagar", "Obrigações a pagar da empresa. Ao pagar, abra a conta e use «Baixar pagamento»; a baixa pode ser parcial.", [c("Lançar uma conta", "Toque em «Nova conta a pagar».", "Informe fornecedor, valor, vencimento e plano de contas.", "Salve.")], {}),
  a("/financeiro/contas-a-receber", "Contas a receber", "Valores a receber dos clientes, vencidos e a vencer. Ao receber, use «Baixar recebimento».", [c("Receber uma conta", "Abra a conta.", "Toque em «Baixar recebimento» e informe valor, data e conta bancária.")], { sugestoes: ["O que está vencido a receber?"] }),
  a("/financeiro/dre", "DRE gerencial", "Resultado do período: receitas, custos e despesas agrupados pelas categorias do DRE."),
  a("/financeiro/fluxo-de-caixa", "Fluxo de caixa", "Entradas e saídas realizadas e previstas, com o saldo projetado."),
  a("/financeiro/boletos", "Boletos emitidos", "Boletos emitidos, vencidos e pagos. A remessa e o retorno ficam nas telas ao lado."),
  a("/financeiro/conciliacao", "Conciliação bancária", "Confere o extrato do banco (OFX) com os lançamentos do sistema.", [c("Conciliar um extrato", "Importe o arquivo OFX.", "Para cada linha, vincule ao lançamento ou crie um novo.")]),
  a("/financeiro/contas-fixas", "Contas fixas", "Despesas e receitas mensais recorrentes, com geração automática dos lançamentos."),
  a("/financeiro/auxiliares", "Contas, plano e categorias", "Plano de contas, categorias do DRE, contas bancárias, formas de pagamento, situações, centros de custo e rateios."),
  a("/fiscal/nfe", "Notas de produtos (NF-e)", "Notas fiscais de produto: rascunho, autorizada, cancelada. Emita pela venda ou crie uma nota avulsa.", [c("Emitir a partir de uma venda", "Abra a venda e selecione «Emitir nota» (ou, na lista de vendas, ⋮ › «Gerar NF-e»).", "Confira os dados na nota; o resultado da SEFAZ aparece nela.")]),
  a("/fiscal/nfse", "Notas de serviços (NFS-e)", "Notas fiscais de serviço emitidas pelo município."),
  a("/fiscal/nfce", "Notas do consumidor (NFC-e)", "Notas fiscais de venda ao consumidor final."),
  a("/fiscal/notas-compras", "Notas de compras", "Notas que os fornecedores emitiram contra a empresa, com a manifestação do destinatário."),
  a("/fiscal/importar-xml", "Importar XML", "Importa o XML de uma nota para dentro do sistema."),
  a("/fiscal/auxiliares", "Impostos e certificado", "Naturezas de operação, grupos de tributação e configurações fiscais, incluindo o certificado digital A1."),
  a("/cadastros/clientes", "Clientes", "Cadastro de clientes, com contatos, endereços e histórico.", [c("Cadastrar um cliente", "Toque em «Novo cliente» (ou tecle N).", "Informe o documento: o sistema consulta os dados.", "Salve.")], { atalhos: LISTA, sugestoes: ["Quais clientes estão sem compras há 90 dias?"] }),
  a("/cadastros/fornecedores", "Fornecedores", "Cadastro de fornecedores.", [], { atalhos: LISTA }),
  a("/cadastros/funcionarios", "Funcionários", "Funcionários, vendedores e o acesso de cada um ao sistema (grupo, lojas, horário, desconto máximo e código de gerente para liberação presencial).", [
    c("Configurar liberação presencial", "Abra o cadastro do funcionário.", "Na seção «Comissão e descontos» (ou na etapa «Comissão e horários» ao cadastrar), defina o código de gerente e salve.", "O código serve para liberar descontos e outras exceções presenciais no atendimento (como venda abaixo do custo ou acima do crédito); ninguém aprova o próprio pedido."),
  ]),
  a("/cadastros/transportadoras", "Transportadoras", "Cadastro de transportadoras usadas nas vendas e notas."),
  a("/cadastros/auxiliares", "Tipos e campos extras", "Tipos de contato e de endereço, campos extras e outros apoios dos cadastros."),
  a("/itens/produtos", "Produtos", "Cadastro de produtos com preço, estoque por loja, variações, composição e dados fiscais.", [c("Cadastrar um produto", "Toque em «Novo produto» (ou tecle N).", "Preencha nome, preço e estoque.", "Salve.")], { atalhos: LISTA, sugestoes: ["Quais produtos estão abaixo do estoque mínimo?"] }),
  a("/itens/servicos", "Serviços", "Cadastro de serviços vendidos.", [], { atalhos: LISTA }),
  a("/itens/etiquetas", "Etiquetas", "Imprime etiquetas de produtos com código de barras."),
  a("/itens/auxiliares", "Grupos, unidades e grades", "Grupos, unidades, grades, tabelas de preço e modelos de etiqueta."),
  a("/marketing/promocoes", "Promoções por e-mail", "Campanhas de e-mail para os clientes, com público salvo e acompanhamento."),
  a("/marketing/bloqueios", "Descadastros e bloqueios", "Quem pediu para não receber e-mails. Esses contatos ficam fora das campanhas."),
  a("/relatorios", "Relatórios", "Relatórios de cadastros, vendas, estoque, financeiro, fiscal e logs. Selecione o grupo, ajuste os filtros e exporte."),
  a("/configuracoes", "Configurações", "Central de configurações da empresa. Use a busca para localizar uma opção."),
  a("/configuracoes/empresa", "Dados da empresa", "Razão social, CNPJ, endereço e regime de cada loja. A nota fiscal é emitida com estes dados."),
  a("/configuracoes/lojas", "Lojas", "Filiais da empresa. Cada loja tem CNPJ e estoque próprios. A numeração dos documentos fica em Configurações › Numerações."),
  a("/configuracoes/grupos", "Grupos de acesso", "Central de acesso da empresa: grupos com matriz tri-estado (herda, concede ou nega) e alcance por registro, ajustes por pessoa, limites de valor, campos sensíveis, modelos, horário e rede, simulador, histórico de versões e perfil de IA. Regras novas só passam a bloquear quando o módulo está ativo na empresa.", [
    c("Montar um grupo e publicar alterações", "Na aba «Grupos», crie ou abra um grupo, ajuste a matriz e a seção «Alcance»; «Salvar grupo» aplica imediatamente.", "Para revisar o impacto antes de aplicar alterações de um grupo existente, clique em «Salvar no rascunho» (não inclui «Alcance») e confira em «Simulador» ou na aba «Histórico».", "Na aba «Histórico», clique em «Publicar» (ou «Enviar para revisão» no modo a quatro mãos) para criar uma nova versão; versões anteriores podem ser restauradas."),
    c("Definir limites e campos sensíveis", "Na aba «Limites», selecione Empresa, Loja, Grupo ou Pessoa e configure os limites editáveis (faixas «Livre até» e «Teto», opções sim/não ou listas permitidas).", "Na aba «Campos», selecione Empresa, Grupo ou Pessoa e defina cada classe como «Ver», «Sempre mascarado», «Oculto» ou «Mascarado, pode mostrar» (botão «Mostrar» com registro na trilha); valores em dinheiro, percentuais e horários só aceitam «Ver» ou «Oculto»."),
    c("Configurar o perfil de IA e ver gastos", "Na aba «IA», selecione Empresa, Grupo ou Pessoa para definir módulos, propostas, canais (sistema, voz, WhatsApp e MCP), campos, histórico em dias e, por grupo, tetos de gasto em US$.", "Clique em «Salvar rascunho» e depois em «Publicar perfil» (o aviso no topo mostra se a IA por perfil já está ativa na empresa).", "Na empresa, a caixa de expurgo de conversas apenas registra a opção e, por enquanto, não exclui conversas. O resumo de gastos aparece em «Meu uso de IA» e «Uso de IA»."),
  ], { sugestoes: ["Quais são os meus limites de venda?", "Como funciona o meu perfil de IA?"] }),
  a("/configuracoes/equipes", "Equipes", "Organiza a árvore de equipes, supervisores e membros. Alimenta o alcance «Equipe» nos cadastros e relatórios e a opção «Supervisor da equipe do solicitante» nos níveis de aprovação. O alcance por equipe definido nos grupos só corta registros nos módulos em modo ativo.", [
    c("Criar e reorganizar equipes", "Toque em «Nova equipe», informe o nome (e, se quiser, a «Equipe superior» e a loja) e salve.", "Abra a equipe e, em «Adicionar pessoa», adicione os supervisores e os membros.", "Para mover uma equipe, arraste no computador ou use «Mover para…» no celular e tablet."),
  ]),
  a("/configuracoes/alcada", "Alçada de compra, pagamento e venda", "Define o valor (e o desconto médio, na venda) a partir do qual um documento exige aprovação, quem aprova em cada nível, substitutos, links de aprovação e política de exportação.", [
    c("Criar uma regra com níveis e substitutos", "Selecione o tipo (Compra, Pagamento ou Venda), a abrangência (Empresa toda ou uma loja) e o valor; clique em «Salvar».", "Clique em «Níveis e prazos» (ou «Fluxo») na regra para configurar níveis, prazos, grupo de escalada e canal de aviso. Os links só são enviados com «Links de aprovação» ativado; no canal de notificação no aparelho, sem aparelho inscrito o link é enviado por e-mail. O canal WhatsApp usa o número da empresa (Configurações, Canais de mensagem) e o celular confirmado de quem aprova; se faltar um dos dois ou o envio falhar, o link é enviado por e-mail com um aviso do motivo.", "Em «Substitutos de quem aprova», cadastre quem cobre o titular durante ausências."),
    c("Aprovar por link e controlar exportações", "Em «Links de aprovação e exportação», ative «Links de aprovação» (uso único, válido por 15 minutos, exige login e código do autenticador acima do valor configurado) e, em «Exportação de listas e relatórios», defina acima de quantas linhas se exige motivo ou aprovação, ative ou não a «Marca de origem no arquivo» e clique em «Salvar» (vale nos módulos em modo ativo)."),
    c("Aprovar vários pedidos de uma vez", "Em «Aprovação em lote», informe o valor por item (vazio = sem lote) e clique em «Salvar».", "Na caixa de aprovações, clique em «Aprovar em lote», marque os pedidos, digite a frase pedida (ex.: APROVAR 2) e confirme. Exportação, liberação de limite do vendedor e pedidos de agente não são incluídos."),
  ]),
  a("/configuracoes/credito-preautorizado", "Crédito pré-autorizado", "Quem aprova libera, antes da visita, um valor de desconto acima do limite dele até uma data, para um cliente ou uma loja se quiser. O vendedor consulta o saldo (inclusive sem conexão) e o servidor confere quando o pedido é recebido.", [
    c("Liberar e revogar um crédito", "O administrador de acessos ativa «Usar o crédito pré-autorizado» (válido apenas com os limites de vendas no modo «Ativo»).", "Em «Liberar crédito», selecione o vendedor, o valor e a data (e, se quiser, a loja, o cliente e o motivo) e clique em «Liberar».", "Para encerrar antes do prazo, clique em «Revogar». Vendas já concluídas não são alteradas.", "O total em aberto que você libera não excede o que você pode aprovar; quem não tem valor máximo de aprovação (nem teto mensal de desconto) não tem teto neste caso, como nas aprovações. Se quem concedeu deixar de aprovar ou passar a ter um máximo menor, o crédito fica suspenso."),
  ]),
  a("/configuracoes/delegacoes", "Delegação de acesso", "Transfere parte do seu acesso a outra pessoa por até 30 dias (férias ou cobertura), quando a delegação estiver ativa na empresa. Só vale em módulos ativos, para quem atende apenas lojas que você também atende, e aplica seu alcance e seus limites.", [
    c("Criar ou revogar uma delegação", "Toque em «Nova delegação», preencha «Usuário substituto», «Início», «Fim (até 30 dias)», «Motivo», marque as ações desejadas e clique em «Delegar».", "Ações de administração de grupos, chaves de API, acesso e emergência não podem ser delegadas; a delegação vale só quando a própria pessoa entra no sistema, nunca em chaves de API nem em agentes (MCP).", "Para encerrar antes do prazo, clique em «Revogar agora» na lista e confirme em «Revogar»."),
  ]),
  a("/configuracoes/seguranca", "Segurança", "Reúne, conforme a sua permissão, alertas de segurança e detecção de anomalias, suas sessões e histórico de acesso, trilha de acesso com verificação de integridade, acesso de emergência, regras de sessão por grupo e exportação dos dados da empresa.", [
    c("Encerrar sessões e configurar regras", "Na aba «Aparelhos e sessões», encerre suas sessões ativas (ou use «Encerrar as outras») e consulte «Meu histórico de acesso». Para confiar ou bloquear aparelhos de uma pessoa, abra Grupos de acesso › aba «Pessoas».", "Na aba «Regras de sessão», defina por grupo o máximo de sessões simultâneas e se exige aparelho confiável (válidos apenas quando o controle novo de Configurações está ativo na empresa)."),
    c("Consultar a trilha e revisar emergências", "Na aba «Trilha de acesso», filtre por período («De»/«Até»), «Evento» ou «Canal» e clique em «Verificar a integridade do período».", "Na aba «Emergências», o dono da empresa pode definir até 3 pessoas adicionais e a duração (15 a 240 minutos). O acesso de emergência exige motivo, código do autenticador, vale só na sessão de tela e pede revisão obrigatória de outra pessoa."),
  ]),
  a("/configuracoes/chaves-api", "Chaves de API (MCP)", "Cria e revoga chaves para agentes de IA (MCP) e automações (Zapier, Make, n8n). A chave nunca tem mais permissões do que quem a criou: as permissões dos escopos dela se limitam às da pessoa, e valem o alcance, os limites, os campos sensíveis e o perfil de IA dela.", [
    c("Conectar um agente com a chave", "Clique em «Nova chave» e deixe a escrita desmarcada para começar apenas com consulta; copie o segredo.", "No programa de IA, cadastre o servidor MCP com o endereço mostrado no alto desta tela e o cabeçalho «Authorization: Bearer» seguido da chave.", "No Claude Code: claude mcp add --transport http nitrous ENDEREÇO --header \"Authorization: Bearer SUA_CHAVE\"."),
    c("Criar uma chave com lista de IPs", "Clique em «Nova chave», dê um nome e marque se permite escrita no MCP ou se é chave para automação.", "Em «IPs permitidos (opcional)», informe IPs ou faixas CIDR para restringir a origem (vazio não cria lista própria; com o controle novo de Configurações ativo, a chave não segue o horário nem a rede de quem a criou; sem ele, o horário e os IPs permitidos dessa pessoa também valem).", "Clique em «Criar chave» e copie o segredo exibido uma única vez; se precisar, revogue imediatamente na lista."),
  ]),
  a("/configuracoes/aprovacoes-mcp", "Aprovações de agentes", "Caixa de pedidos de escrita feitos por agentes de IA. Exibe as alterações antes de salvar no sistema. Os limites são contados para quem solicitou; na aba «Regras», quem configura pode desativar «Quem conectou o agente pode aprovar o pedido dele» para exigir outra pessoa na aprovação.", [
    c("Revisar e aprovar um pedido", "Abra o pedido pendente na lista para conferir os campos alterados.", "Clique em «Aprovar e executar» e confirme, ou em «Rejeitar» informando o motivo.", "Se a execução ultrapassar um limite de quem pediu, o pedido fica marcado como «falhou» com o motivo da recusa (nada é salvo).", "Nesse caso, com «Liberar o limite do vendedor ao aprovar» ativado na aba «Regras», quem tem o código de gerente ou a alçada de aprovar (e não pediu) tem a opção «Liberar o limite e executar» enquanto o pedido não expira; os demais veem a quem solicitar."),
  ]),
  a("/configuracoes/aplicativos", "Aplicativos conectados", "Lista os aplicativos conectados via OAuth (como clientes MCP) e o que cada um recebeu (só consultar, ou consultar e alterar): os seus e, para quem tem a permissão de chaves de API, os de todas as pessoas da empresa. Revogue imediatamente a conexão que não reconhecer ou não usar mais.", [
    c("Conectar um aplicativo (OAuth)", "No programa de IA (Claude, ChatGPT ou outro), adicione um conector ou servidor MCP com o endereço do Nitrous no navegador seguido de «/mcp».", "O navegador abre o Nitrous: entre, confira o nome do aplicativo, o endereço de retorno e o que ele poderá fazer, selecione o acesso («Só consultar» ou «Consultar e alterar») e a loja e clique em «Permitir».", "A conexão aparece nesta lista; para encerrar o acesso, revogue."),
    c("Saber o que o aplicativo pode fazer", "Quando o programa pede para alterar (o Claude e o ChatGPT pedem), a tela «Permitir» vem em «Consultar e alterar»; para permitir apenas consulta, marque «Só consultar». A opção aplica-se àquela conexão: para alterar, revogue e conecte novamente.", "Por padrão, o que o agente tentar salvar aguarda aprovação em Configurações › Aprovações de agentes, e a nota fiscal fica bloqueada."),
    c("Conectar com chave de API", "Se o programa não fizer OAuth, ou para apenas consulta, crie a chave em Configurações › Chaves de API (MCP), que pede a permissão de chaves de API, e informe-a como «Authorization: Bearer».", "O ChatGPT não aceita chave: para apenas consulta nele, marque «Só consultar» na tela «Permitir»."),
  ]),
  a("/comunicados", "Comunicados", "Comunicados do escritório para a equipe. Os que exigem confirmação ficam em destaque no Início até você confirmar a leitura."),
  a("/notificacoes", "Notificações", "Avisos do sistema, como vencimentos e notas. Em «Preferências» você seleciona o que receber."),
];

const partes = (p: string) => p.split("/").filter(Boolean);

/** Acha a ajuda da tela: o padrão mais específico que casa com o caminho (sub-telas herdam a da tela-mãe). */
export function acharAjuda(caminho: string): Ajuda | undefined {
  const cam = partes(caminho.split("?")[0]);
  let melhor: Ajuda | undefined;
  let nota = -1;
  for (const h of AJUDAS) {
    const pad = partes(h.padrao);
    const exato = pad.length === 0;
    if (exato ? cam.length !== 0 : pad.length > cam.length) continue;
    if (!pad.every((s, i) => s.startsWith("$") || s === cam[i])) continue;
    if (pad.length > nota) { melhor = h; nota = pad.length; }
  }
  return melhor;
}
