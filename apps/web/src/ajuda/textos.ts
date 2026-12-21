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
  a("/", "Painel", "O Painel reúne os números do período: vendas, financeiro, estoque e cadastros. Troque o período, as lojas e a comparação no topo.", [
    c("Montar o meu painel", "Toque em «Personalizar».", "Arraste, troque o tamanho ou adicione widgets.", "Toque em «Salvar» e dê um nome ao layout."),
    c("Ver o detalhe de um número", "Toque em «Abrir» no canto do widget.", "O relatório de origem abre já com o período."),
  ], { sugestoes: ["Quanto vendi este mês?", "O que está vencido a receber?"] }),
  a("/orcamentos", "Orçamentos", "Propostas para o cliente. Quando ele aceita, o mesmo orçamento vira venda.", [
    c("Criar um orçamento", "Toque em «Novo orçamento».", "Escolha o cliente e adicione os itens.", "Salve e envie ao cliente pelo link."),
    c("Transformar em venda", "Abra o orçamento.", "Toque em «Gerar venda»."),
  ], { atalhos: SO_N, sugestoes: ["Quais orçamentos vencem esta semana?"] }),
  a("/vendas", "Vendas", "Todas as vendas do período, com a situação de cada uma. Abra uma venda para imprimir, enviar ao cliente, trocar a situação ou gerar a nota.", [
    c("Registrar uma venda", "Toque em «Nova venda».", "Escolha o cliente, os itens e as parcelas.", "Salve."),
    c("Gerar a nota fiscal", "Na lista, toque em ⋮ na linha da venda e escolha «Gerar NF-e», «Gerar NFC-e» ou «Gerar NFS-e».", "Ou abra a venda e use «Emitir nota» (NF-e) ou «Gerar NFC-e».", "Confira os dados na nota e emita por lá."),
  ], { atalhos: SO_N, sugestoes: ["Quais vendas estão em aberto há mais de 7 dias?", "Quanto vendi este mês?"] }),
  a("/vendas/devolucoes", "Trocas e devoluções", "Registra o que o cliente devolveu ou trocou e como o valor volta: estorno ou vale-compras.", [c("Registrar uma devolução", "Toque em «Nova devolução» e escolha a venda.", "Marque os itens devolvidos.", "Escolha o destino do valor e salve.")]),
  a("/vendas/vale-compras", "Vale-compras", "Créditos do cliente, gerados em trocas e devoluções. O saldo abate vendas futuras."),
  a("/vendas/comissoes", "Comissões", "Comissão dos vendedores no período, calculada pelas vendas. Sem a permissão de ver todos, aparece só a sua."),
  a("/vendas/auxiliares", "Vendas: opções auxiliares", "Cadastros de apoio: canais de venda, formas de pagamento, situações, motivos de perda, modelos de mensagem e metas."),
  a("/estoque/movimentacoes", "Movimentações de estoque", "Todo o histórico de entradas e saídas, com o saldo depois de cada movimento."),
  a("/estoque/lotes", "Lotes e validade", "Lotes dos produtos e o que está perto de vencer.", [], { sugestoes: ["O que vence nos próximos 30 dias?"] }),
  a("/estoque/custos", "Custo por loja", "Custo médio e saldo de cada produto, por loja."),
  a("/estoque/ajustes", "Ajustes de estoque", "Corrige o saldo (perda, quebra, contagem). Cada ajuste fica registrado com o motivo.", [c("Fazer um ajuste", "Toque em «Novo ajuste».", "Escolha a loja e os produtos com a nova quantidade.", "Informe o motivo e salve.")], { atalhos: [["Salvar", ["Ctrl", "S"]]] }),
  a("/estoque/transferencias", "Transferências", "Move produtos de uma loja para outra. O saldo sai de uma e entra na outra."),
  a("/estoque/cotacoes", "Cotações", "Pede preços a vários fornecedores e compara as respostas."),
  a("/estoque/compras-produtos", "Compras de produtos", "Compras de mercadoria. Ao dar entrada, o estoque e o custo são atualizados.", [c("Registrar uma compra", "Toque em «Nova compra».", "Escolha o fornecedor e os itens.", "Confira as parcelas e salve.")]),
  a("/estoque/compras-servicos", "Compras de serviços", "Compras de serviços, sem movimento de estoque."),
  a("/estoque/auxiliares", "Estoque: opções auxiliares", "Cadastros de apoio do estoque, como situações de compra e motivos de perda."),
  a("/financeiro/contas-a-pagar", "Contas a pagar", "O que a empresa deve pagar. Abra a conta e use «Baixar pagamento» quando pagar; a baixa pode ser parcial.", [c("Lançar uma conta", "Toque em «Nova conta a pagar».", "Informe fornecedor, valor, vencimento e plano de contas.", "Salve.")], {}),
  a("/financeiro/contas-a-receber", "Contas a receber", "O que os clientes devem à empresa, com vencidos e a vencer. Use «Baixar recebimento» ao receber.", [c("Receber uma conta", "Abra a conta.", "Toque em «Baixar recebimento» e informe valor, data e conta bancária.")], { sugestoes: ["O que está vencido a receber?"] }),
  a("/financeiro/dre", "DRE gerencial", "Resultado do período: receitas, custos e despesas agrupados pelas categorias do DRE."),
  a("/financeiro/fluxo-de-caixa", "Fluxo de caixa", "Entradas e saídas realizadas e previstas, com o saldo projetado."),
  a("/financeiro/boletos", "Boletos bancários", "Boletos emitidos, vencidos e pagos. A remessa e o retorno ficam nas telas ao lado."),
  a("/financeiro/conciliacao", "Conciliação bancária", "Confere o extrato do banco (OFX) com os lançamentos do sistema.", [c("Conciliar um extrato", "Importe o arquivo OFX.", "Para cada linha, vincule ao lançamento ou crie um novo.")]),
  a("/financeiro/contas-fixas", "Contas fixas", "Despesas e receitas que se repetem todo mês e geram os lançamentos sozinhas."),
  a("/financeiro/auxiliares", "Financeiro: opções auxiliares", "Plano de contas, categorias do DRE, contas bancárias, formas de pagamento, situações, centros de custo e rateios."),
  a("/fiscal/nfe", "Notas de produtos (NF-e)", "Notas fiscais de produto: rascunho, autorizada, cancelada. Emita pela venda ou crie uma nota avulsa.", [c("Emitir a partir de uma venda", "Abra a venda e escolha «Emitir nota» (ou, na lista de vendas, ⋮ › «Gerar NF-e»).", "Confira os dados na nota; o resultado da SEFAZ aparece nela.")]),
  a("/fiscal/nfse", "Notas de serviços (NFS-e)", "Notas fiscais de serviço emitidas pelo município."),
  a("/fiscal/nfce", "Notas do consumidor (NFC-e)", "Notas fiscais de venda ao consumidor final."),
  a("/fiscal/notas-compras", "Notas de compras", "Notas que os fornecedores emitiram contra a empresa, com a manifestação do destinatário."),
  a("/fiscal/importar-xml", "Importar XML", "Importa o XML de uma nota para dentro do sistema."),
  a("/fiscal/auxiliares", "Fiscal: opções auxiliares", "Naturezas de operação, grupos de tributação e configurações fiscais, incluindo o certificado digital A1."),
  a("/cadastros/clientes", "Clientes", "Cadastro de clientes, com contatos, endereços e histórico.", [c("Cadastrar um cliente", "Toque em «Novo cliente» (ou tecle N).", "Informe o documento: o sistema consulta os dados.", "Salve.")], { atalhos: LISTA, sugestoes: ["Quais clientes não compram há 90 dias?"] }),
  a("/cadastros/fornecedores", "Fornecedores", "Cadastro de fornecedores.", [], { atalhos: LISTA }),
  a("/cadastros/funcionarios", "Funcionários", "Funcionários, vendedores e o acesso de cada um ao sistema (grupo, lojas, horário, desconto máximo e código de gerente para liberação presencial).", [
    c("Configurar liberação presencial", "Abra o cadastro do funcionário.", "Na seção «Comissão e descontos» (ou na etapa «Comissão e horários» ao cadastrar), defina o código de gerente e salve.", "O código serve para liberar descontos e outras exceções presenciais no atendimento (como venda abaixo do custo ou acima do crédito); ninguém aprova o próprio pedido."),
  ]),
  a("/cadastros/transportadoras", "Transportadoras", "Cadastro de transportadoras usadas nas vendas e notas."),
  a("/cadastros/auxiliares", "Cadastros: opções auxiliares", "Tipos de contato e de endereço, campos extras e outros apoios dos cadastros."),
  a("/itens/produtos", "Produtos", "Cadastro de produtos com preço, estoque por loja, variações, composição e dados fiscais.", [c("Cadastrar um produto", "Toque em «Novo produto» (ou tecle N).", "Preencha nome, preço e estoque.", "Salve.")], { atalhos: LISTA, sugestoes: ["Quais produtos estão abaixo do estoque mínimo?"] }),
  a("/itens/servicos", "Serviços", "Cadastro de serviços vendidos.", [], { atalhos: LISTA }),
  a("/itens/etiquetas", "Etiquetas", "Imprime etiquetas de produtos com código de barras."),
  a("/itens/auxiliares", "Itens: opções auxiliares", "Grupos, unidades, grades, tabelas de preço e modelos de etiqueta."),
  a("/marketing/promocoes", "Promoções por e-mail", "Campanhas de e-mail para os clientes, com público salvo e acompanhamento."),
  a("/marketing/bloqueios", "Descadastros e bloqueios", "Quem pediu para não receber e-mails. Esses contatos ficam fora das campanhas."),
  a("/relatorios", "Relatórios", "Relatórios de cadastros, vendas, estoque, financeiro, fiscal e logs. Escolha o grupo, ajuste os filtros e exporte."),
  a("/configuracoes", "Configurações", "Central de configurações da empresa. Use a busca para achar uma opção."),
  a("/configuracoes/empresa", "Dados da empresa", "Razão social, CNPJ, endereço e regime de cada loja. A nota fiscal sai com estes dados."),
  a("/configuracoes/lojas", "Lojas", "Filiais da empresa. Cada loja tem CNPJ e estoque próprios. A numeração dos documentos fica em Configurações › Numerações."),
  a("/configuracoes/grupos", "Grupos de acesso", "Central de acesso da empresa: grupos com matriz tri-estado (herdar, conceder ou negar) e alcance por registro, ajustes por pessoa, limites de valor, campos sensíveis, modelos, horário e rede, simulador, histórico de versões e perfil de IA. Mudanças novas só passam a bloquear quando o módulo está ativo na empresa.", [
    c("Montar um grupo e publicar mudanças", "Na aba «Grupos», crie ou abra um grupo, ajuste a matriz e a seção «Alcance».", "Confira quem seria afetado em «Simulador» ou na aba «Histórico».", "Na aba «Histórico», clique em «Publicar» para criar uma nova versão; você pode restaurar versões anteriores quando precisar."),
    c("Definir limites e campos sensíveis", "Na aba «Limites», escolha Empresa, Loja, Grupo ou Pessoa e preencha «Livre até» e «Teto».", "Na aba «Campos», escolha se cada classe aparece normal («Ver»), sempre mascarada, oculta ou mascarada com o botão «Mostrar» (que registra o acesso)."),
    c("Configurar o perfil de IA e ver gastos", "Na aba «IA», escolha Empresa, Grupo ou Pessoa para definir módulos, propostas, canais (sistema, voz, WhatsApp e MCP), campos, histórico em dias e, por grupo, tetos de gasto em US$ (tetos individuais ficam na aba «Limites»).", "Salve o rascunho e clique em «Publicar perfil» (o aviso no topo mostra se a IA por perfil já está ativa na empresa).", "A caixa de expurgo de conversas apenas guarda a escolha hoje e não apaga conversas. O resumo de gastos aparece em «Meu uso de IA» e «Uso de IA»."),
  ], { sugestoes: ["Quais são os meus limites de venda?", "Como funciona o meu perfil de IA?"] }),
  a("/configuracoes/equipes", "Equipes", "Organiza a árvore de equipes, supervisores e membros. Alimenta o alcance «Equipe» nos cadastros e relatórios e a escalada para o supervisor nas aprovações.", [
    c("Criar e reorganizar equipes", "Toque em «Nova equipe», informe o nome (e, se quiser, a «Equipe de cima» e a loja) e salve.", "Abra a equipe e, em «Adicionar pessoa», adicione os supervisores e os membros.", "Para mudar uma equipe de lugar, arraste no computador ou use «Mover para…» no celular e tablet."),
  ]),
  a("/configuracoes/alcada", "Alçada de compra, pagamento e venda", "Define a partir de que valor (e desconto médio na venda) um documento precisa de aprovação, quem aprova em cada nível, substitutos, links por e-mail e limite de linhas para exportação.", [
    c("Criar uma regra com níveis e substitutos", "Escolha o tipo (Compra, Pagamento ou Venda), a loja ou empresa toda e o valor; clique em «Salvar».", "Abra o editor de fluxo da regra para configurar níveis, prazos, escalada e canal de aviso (hoje o link sai por e-mail; a opção de WhatsApp cai no e-mail).", "Em «Substitutos de quem aprova», indique quem cobre o titular durante ausências."),
    c("Aprovar por link e controlar exportações", "Em «Links de aprovação e exportação», ligue o envio por link (uso único, válido por 15 minutos, exige login e código do autenticador acima do teto) e defina o limite de linhas que pede motivo e aprovação nas exportações."),
  ]),
  a("/configuracoes/delegacoes", "Delegação de acesso", "Passa parte do seu acesso a outra pessoa por até 30 dias (férias ou cobertura), quando a delegação estiver ativa na empresa. Só vale em módulos ativos, para quem atende apenas lojas que você também atende, e herda o seu alcance e os seus limites.", [
    c("Criar ou revogar uma delegação", "Toque em «Nova delegação», escolha a pessoa, o período (até 30 dias), informe o «Motivo» e marque as ações que deseja delegar.", "Ações de administração de grupos, chaves de API, acesso e emergência não podem ser delegadas; a delegação vale só na sessão de tela/API.", "Para encerrar antes do prazo, clique em «Revogar agora» na lista e confirme em «Revogar»."),
  ]),
  a("/configuracoes/seguranca", "Segurança", "Reúne alertas de segurança e anomalias, aparelhos e sessões, seu histórico de acesso, trilha de acesso com verificação de integridade, acesso de emergência, regras de sessão por grupo e exportação de dados da empresa.", [
    c("Encerrar sessões e configurar regras", "Na aba «Aparelhos e sessões», encerre sessões, confie em aparelhos ou bloqueie acessos suspeitos e consulte «Meu histórico de acesso».", "Na aba «Regras de sessão», defina por grupo o máximo de sessões simultâneas e se exige aparelho confiável."),
    c("Consultar a trilha e revisar emergências", "Na aba «Trilha de acesso», filtre por período, evento ou canal e clique para verificar a integridade da cadeia.", "Na aba «Emergências», o dono da empresa pode definir até 3 pessoas adicionais e a duração (15 a 240 minutos). O acesso de emergência exige motivo, código do autenticador, vale só na sessão de tela e pede revisão obrigatória de outra pessoa."),
  ]),
  a("/configuracoes/chaves-api", "Chaves de API (MCP)", "Cria e revoga chaves para agentes de IA (MCP) e automações (Zapier, Make, n8n). Cada chave herda permissões, alcance, limites, campos sensíveis e perfil de IA de quem a criou.", [
    c("Criar uma chave com lista de IPs", "Clique em «Nova chave», dê um nome e escolha o escopo (só leitura, leitura e escrita ou automação).", "Em «IPs permitidos», informe IPs ou faixas CIDR se quiser restringir a origem (vazio libera qualquer IP; com regras de sessão ativas, a chave não herda o horário nem a rede de quem criou).", "Guarde o segredo exibido uma única vez; se precisar, revogue na hora na lista."),
  ]),
  a("/configuracoes/aprovacoes-mcp", "Aprovações de agentes", "Caixa de pedidos de escrita feitos por agentes MCP. Mostra o que muda (antes e depois) antes de gravar no sistema. Os limites e o alcance contam sempre contra quem solicitou; na aba «Regras», você pode desligar «Quem conectou o agente pode aprovar o pedido dele» para exigir outra pessoa na aprovação.", [
    c("Revisar e aprovar um pedido", "Abra o pedido pendente na lista para conferir os campos alterados.", "Clique em «Aprovar» para executar a ação ou «Rejeitar» informando o motivo.", "Se a execução ultrapassar um limite de quem pediu que também exige aprovação, o pedido marca a falha com o motivo."),
  ]),
  a("/configuracoes/aplicativos", "Aplicativos conectados", "Lista os aplicativos conectados à sua conta via OAuth (como clientes MCP) e os escopos concedidos. Revogue qualquer conexão na hora se não reconhecer ou não usar mais."),
  a("/comunicados", "Comunicados", "Recados do escritório para a equipe. Quem pede confirmação fica em destaque no Início até você confirmar a leitura."),
  a("/notificacoes", "Notificações", "Avisos do sistema, como vencimentos e notas. Em «Preferências» você escolhe o que receber."),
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
