import {
  AddressBook,
  CalendarBlank,
  ChartLine,
  GearSix,
  Globe,
  House,
  Megaphone,
  Package,
  Receipt,
  SealCheck,
  ShoppingCart,
  Wallet,
  type Icon,
} from "@phosphor-icons/react";

/**
 * Uma tela no menu. `label` é o nome curto, lido junto do título do grupo («Contas» › «A pagar»); onde não há esse contexto
 * (Ctrl K, dica, leitor de tela, título da aba) vale `nome`, que precisa conter o `label` (WCAG 2.5.3, «rótulo no nome»).
 * `tambem`: segunda permissão exigida junto com `perm` (cada uma aceita alternativas com "|").
 * `search`: parâmetro da URL que separa duas entradas do mesmo caminho (Metas é uma aba de «Configurações de vendas»).
 * `busca`: nomes antigos e sinônimos que o Ctrl K também acha.
 */
export type Sub = { label: string; to: string; nome?: string; perm?: string; tambem?: string; search?: Record<string, string>; busca?: string; emBreve?: boolean; kbd?: string };
/** Subcategoria do submenu. Sem título só quando o módulo tem um grupo único ou um atalho solto no alto. */
export type Grupo = { titulo?: string; itens: Sub[] };
export type Modulo = { id: string; label: string; icon: Icon; to?: string; kbd?: string; grupos?: Grupo[]; emBreve?: boolean; sep?: boolean; busca?: string;
  /** Módulo sem submenu que só aparece para quem tem a permissão (alternativas com "|"). */ perm?: string;
  /** Telas da casca que não são item do menu mas são deste módulo: acendem o ícone dele. */ rotas?: string[] };

export const subVisivel = (can: (perm: string) => boolean, s: Sub) => (!s.perm || can(s.perm)) && (!s.tambem || can(s.tambem));
export const nomeCompleto = (s: Sub) => s.nome ?? s.label;
export const itensDe = (m: Pick<Modulo, "grupos">): Sub[] => (m.grupos ?? []).flatMap((g) => g.itens);
/** Grupos com as entradas que a pessoa pode abrir; grupo que fica vazio some. */
export const gruposVisiveis = (can: (perm: string) => boolean, m: Pick<Modulo, "grupos">): Grupo[] =>
  (m.grupos ?? []).map((g) => ({ ...g, itens: g.itens.filter((s) => subVisivel(can, s)) })).filter((g) => g.itens.length > 0);
/** O módulo aparece: com submenu, se sobra alguma entrada; sem submenu, se a permissão dele permite. */
export const moduloVisivel = (can: (perm: string) => boolean, m: Modulo) => (m.grupos ? gruposVisiveis(can, m).length > 0 : !m.perm || can(m.perm));

const RELATORIOS_ALGUM = "relatorios.cadastros.ver|relatorios.vendas.ver|relatorios.estoque.ver|relatorios.financeiro.ver|relatorios.fiscal.ver|relatorios.logs.ver";

// Ordem e conteúdo do menu (MENU-62, aprovado pelo Rafael em 25/12/2026): cada tela num lugar só, em módulo › subcategoria.
// Módulos com "grupos" abrem o submenu ao passar o mouse (regra 5). Rotas e permissões não mudaram com a reorganização.
export const modulos: Modulo[] = [
  { id: "inicio", label: "Início", icon: House, to: "/", rotas: ["/notificacoes", "/comunicados", "/painel", "/em-breve", "/servicos"] },
  { id: "agenda", label: "Agenda", icon: CalendarBlank, kbd: "G A", grupos: [
    { itens: [
      { label: "Minha agenda", to: "/agenda", perm: "agenda.ver" },
      { label: "Agenda da equipe", to: "/agenda/equipe", perm: "agenda.equipe.ver" },
      { label: "Tarefas", to: "/agenda/tarefas", perm: "agenda.ver" },
      { label: "Retornos", to: "/agenda/retornos", perm: "agenda.ver" },
      { label: "Aniversariantes", to: "/relatorios/cadastros/aniversariantes", perm: "relatorios.cadastros.ver" },
      { label: "Configurações da agenda", to: "/agenda/configuracoes", perm: "agenda.ver", busca: "configurar agenda" },
    ] },
  ] },
  { id: "vendas", label: "Vendas", icon: Receipt, sep: true, grupos: [
    { titulo: "Vendas", itens: [
      { label: "Orçamentos", to: "/orcamentos", perm: "vendas.orcamentos.ver", busca: "vender" },
      { label: "Vendas", to: "/vendas", perm: "vendas.vendas.ver", busca: "vender" },
      { label: "Entregas", to: "/vendas/entregas", perm: "vendas.entregas.ver", busca: "vender" },
      { label: "Conversas", to: "/vendas/conversas", perm: "conversas.ver", busca: "vender" },
    ] },
    { titulo: "Pós-venda", itens: [
      { label: "Trocas e devoluções", to: "/vendas/devolucoes", perm: "vendas.devolucoes.ver" },
      { label: "Garantia", to: "/vendas/garantia", perm: "vendas.vendas.ver|vendas.devolucoes.ver" },
      { label: "Vale-compras", to: "/vendas/vale-compras", perm: "vendas.vales.ver" },
    ] },
    { titulo: "Visitas e clientes novos", itens: [
      { label: "CRM de campo", to: "/vendas/crm-campo", perm: "rotas.ver|rotas.editar" },
      { label: "Rotas de visita", to: "/vendas/rotas-visita", perm: "rotas.ver|rotas.editar" },
      { label: "Prospecção", to: "/cadastros/prospeccao", perm: "*", busca: "leads clientes novos" },
      { label: "Carteira e territórios", to: "/cadastros/carteira", perm: "cadastros.carteira.ver|cadastros.carteira.editar|cadastros.carteira.transferir" },
    ] },
    { titulo: "Vendedores", itens: [
      { label: "Metas", nome: "Metas de vendas", to: "/vendas/auxiliares", search: { aba: "metas" }, perm: "vendas.metas.ver" },
      { label: "Comissões", to: "/vendas/comissoes", perm: "vendas.comissoes.ver" },
      { label: "Saldo flex", to: "/vendas/flex", perm: "vendas.flex.ver|vendas.flex.gerir|vendas.orcamentos.ver|vendas.vendas.ver" },
    ] },
    { titulo: "Configurações", itens: [
      { label: "Configurações de vendas", to: "/vendas/auxiliares", perm: "vendas.auxiliares.ver|vendas.metas.ver", busca: "configurar vendas opções auxiliares situações canais de venda formas de pagamento motivos de perda frete próprio veículos" },
    ] },
  ] },
  { id: "canais", label: "Vendas online", icon: Globe, busca: "canais de venda marketplaces loja virtual", grupos: [
    { titulo: "Vendas", itens: [
      { label: "Anúncios", to: "/canais/anuncios", perm: "canais.anuncios.ver", busca: "vender" },
      { label: "Pedidos dos canais", to: "/canais/pedidos", perm: "canais.pedidos.ver", busca: "vender" },
      { label: "Etiquetas de envio", to: "/canais/etiquetas", perm: "canais.pedidos.ver", busca: "etiquetas dos canais vender" },
      { label: "Perguntas", to: "/canais/perguntas", perm: "canais.perguntas.ver", busca: "mensagens dos compradores vender" },
    ] },
    { titulo: "Recebimentos", itens: [
      { label: "Tarifas e repasses", to: "/canais/repasses", perm: "canais.repasses.ver", busca: "receber" },
    ] },
    { titulo: "Configurações", itens: [
      { label: "Canais conectados", to: "/canais", perm: "canais.ver", busca: "configurar canais contas mercado livre shopee amazon" },
      { label: "Dados de consumidores", to: "/canais/privacidade", perm: "canais.configurar", busca: "configurar" },
      { label: "Configurações de canais", to: "/canais/configuracoes", perm: "canais.ver", busca: "configurar canais dos canais" },
    ] },
  ] },
  { id: "cadastros", label: "Cadastros", icon: AddressBook, sep: true, grupos: [
    { titulo: "Produtos e serviços", itens: [
      { label: "Produtos", to: "/itens/produtos", perm: "itens.produtos.ver", busca: "itens mercadorias" },
      { label: "Serviços", to: "/itens/servicos", perm: "itens.servicos.ver", busca: "itens" },
      { label: "Etiquetas de produtos", to: "/itens/etiquetas", perm: "itens.produtos.ver", busca: "itens imprimir etiquetas" },
    ] },
    { titulo: "Preços", itens: [
      { label: "Reajuste de preços", to: "/itens/reajuste-precos", perm: "itens.produtos.editar", busca: "itens ajustar preços em massa" },
      { label: "Preços dos concorrentes", to: "/itens/precos-concorrentes", perm: "precos.concorrentes.ver", busca: "itens" },
    ] },
    { titulo: "Pessoas e empresas", itens: [
      { label: "Clientes", to: "/cadastros/clientes", perm: "cadastros.clientes.ver", kbd: "G C" },
      { label: "Fornecedores", to: "/cadastros/fornecedores", perm: "cadastros.fornecedores.ver" },
      { label: "Transportadoras", to: "/cadastros/transportadoras", perm: "cadastros.transportadoras.ver" },
      { label: "Funcionários", to: "/cadastros/funcionarios", perm: "cadastros.funcionarios.ver" },
    ] },
    { titulo: "Configurações", itens: [
      { label: "Grupos, unidades e grades", to: "/itens/auxiliares", perm: "itens.auxiliares.ver", busca: "configurar itens opções auxiliares tabelas de preço modelos de etiqueta" },
      { label: "Tipos e campos extras", to: "/cadastros/auxiliares", perm: "cadastros.auxiliares.ver", busca: "configurar cadastros opções auxiliares contato endereço" },
    ] },
  ] },
  { id: "compras", label: "Compras", icon: ShoppingCart, grupos: [
    { titulo: "Compras", itens: [
      { label: "Cotações", to: "/estoque/cotacoes", perm: "estoque.cotacoes.ver" },
      { label: "De produtos", nome: "Compras de produtos", to: "/estoque/compras-produtos", perm: "estoque.compras.ver" },
      { label: "De serviços", nome: "Compras de serviços", to: "/estoque/compras-servicos", perm: "estoque.compras.ver" },
    ] },
    { titulo: "Notas dos fornecedores", itens: [
      { label: "Notas de compras", to: "/fiscal/notas-compras", perm: "fiscal.compras.ver", busca: "manifestação do destinatário" },
      { label: "Importar XML", to: "/fiscal/importar-xml", perm: "fiscal.notas.criar", busca: "entrada de nota" },
    ] },
    { titulo: "Configurações", itens: [
      { label: "Configurações de compras", to: "/estoque/auxiliares", perm: "estoque.auxiliares.ver", busca: "configurar compras estoque opções auxiliares situações de compra centros de custo modelos de e-mail" },
    ] },
  ] },
  { id: "estoque", label: "Estoque", icon: Package, grupos: [
    { titulo: "Operações", itens: [
      { label: "Movimentações", to: "/estoque/movimentacoes", perm: "estoque.movimentacoes.ver", busca: "dia a dia" },
      { label: "Transferências", to: "/estoque/transferencias", perm: "estoque.transferencias.ver", busca: "entre lojas" },
      { label: "Lista de espera", to: "/estoque/lista-espera", perm: "estoque.movimentacoes.ver|vendas.orcamentos.ver|vendas.vendas.ver" },
    ] },
    { titulo: "Conferência", itens: [
      { label: "Contagens", to: "/estoque/contagens", perm: "estoque.contagens.ver", busca: "inventário balanço conferir" },
      { label: "Ajustes", nome: "Ajustes de estoque", to: "/estoque/ajustes", perm: "estoque.ajustes.ver", busca: "conferir" },
      { label: "Lotes e validade", to: "/estoque/lotes", perm: "estoque.movimentacoes.ver|relatorios.estoque.ver", busca: "conferir" },
      { label: "Custo por loja", to: "/estoque/custos", perm: "relatorios.custos.ver", busca: "conferir" },
    ] },
  ] },
  { id: "financeiro", label: "Financeiro", icon: Wallet, sep: true, grupos: [
    { titulo: "Contas", itens: [
      { label: "A pagar", nome: "Contas a pagar", to: "/financeiro/contas-a-pagar", perm: "financeiro.pagar.ver" },
      { label: "A receber", nome: "Contas a receber", to: "/financeiro/contas-a-receber", perm: "financeiro.receber.ver" },
      { label: "Fixas", nome: "Contas fixas", to: "/financeiro/contas-fixas", perm: "financeiro.pagar.ver", busca: "despesas recorrentes" },
    ] },
    { titulo: "Banco e cartões", itens: [
      { label: "Conciliação bancária", to: "/financeiro/conciliacao", perm: "financeiro.pagar.ver|financeiro.receber.ver", busca: "extrato ofx" },
      { label: "Transferência entre contas", to: "/financeiro/transferencia", perm: "financeiro.pagar.ver|financeiro.receber.ver" },
      { label: "Cartões de crédito", to: "/financeiro/cartoes", perm: "financeiro.pagar.ver" },
      { label: "Cheques recebidos", to: "/financeiro/cheques", perm: "financeiro.cheques.ver" },
    ] },
    { titulo: "Boletos", itens: [
      { label: "Emitidos", nome: "Boletos emitidos", to: "/financeiro/boletos", perm: "financeiro.boletos.ver", busca: "boletos bancários" },
      { label: "Exportar remessa", to: "/financeiro/boletos/remessa", perm: "financeiro.boletos.exportar", busca: "boletos cnab" },
      { label: "Importar retorno", to: "/financeiro/boletos/retorno", perm: "financeiro.boletos.importar", busca: "boletos cnab" },
    ] },
    { titulo: "Créditos", itens: [
      { label: "Crédito do cliente", to: "/financeiro/credito-cliente", perm: "financeiro.receber.ver", tambem: "acesso:credito" },
      { label: "Adiantamentos", to: "/financeiro/adiantamentos", perm: "financeiro.pagar.ver" },
    ] },
    { titulo: "Resultado", itens: [
      { label: "Fluxo de caixa", to: "/financeiro/fluxo-de-caixa", perm: "financeiro.relatorios.ver" },
      { label: "DRE gerencial", to: "/financeiro/dre", perm: "financeiro.relatorios.ver" },
      { label: "Orçamento de despesas", to: "/financeiro/orcamento", perm: "financeiro.orcamento.ver", busca: "orçado realizado" },
    ] },
    { titulo: "Configurações", itens: [
      { label: "Contas, plano e categorias", to: "/financeiro/auxiliares", perm: "financeiro.auxiliares.ver", busca: "configurar opções auxiliares plano de contas contas bancárias formas de pagamento centros de custo" },
    ] },
  ] },
  { id: "fiscal", label: "Fiscal", icon: SealCheck, grupos: [
    { titulo: "Notas", itens: [
      { label: "De produtos (NF-e)", nome: "Notas de produtos (NF-e)", to: "/fiscal/nfe", perm: "fiscal.notas.ver" },
      { label: "Do consumidor (NFC-e)", nome: "Notas do consumidor (NFC-e)", to: "/fiscal/nfce", perm: "fiscal.notas.ver", busca: "cupom" },
      { label: "De serviços (NFS-e)", nome: "Notas de serviços (NFS-e)", to: "/fiscal/nfse", perm: "fiscal.nfse.ver" },
      { label: "De transporte (MDF-e)", nome: "Notas de transporte (MDF-e)", to: "/fiscal/mdfe", perm: "fiscal.mdfe.ver", busca: "manifesto de carga" },
    ] },
    { titulo: "Conferência", itens: [
      { label: "Divergências", to: "/fiscal/divergencias", perm: "fiscal.notas.ver", busca: "conferir" },
    ] },
    { titulo: "Configurações", itens: [
      { label: "Impostos e certificado", to: "/fiscal/auxiliares", perm: "fiscal.auxiliares.ver", busca: "configurar opções auxiliares naturezas de operação tributação certificado digital csc" },
    ] },
  ] },
  { id: "marketing", label: "Marketing", icon: Megaphone, sep: true, grupos: [
    { titulo: "Ofertas", itens: [
      { label: "Promoções e cupons", to: "/itens/promocoes", perm: "itens.promocoes.ver", busca: "itens desconto" },
      { label: "Fidelidade", to: "/marketing/fidelidade", perm: "marketing.fidelidade.ver", busca: "pontos cashback" },
    ] },
    { titulo: "Mensagens", itens: [
      { label: "Campanhas", to: "/marketing/campanhas", perm: "marketing.campanhas.ver|marketing.campanhas.editar" },
      { label: "Promoções por e-mail", to: "/marketing/promocoes", perm: "marketing.promocoes.ver|marketing.promocoes.editar" },
      { label: "Jornadas por gatilho", to: "/marketing/jornadas", perm: "marketing.promocoes.ver|marketing.promocoes.editar|marketing.promocoes.enviar" },
      { label: "Descadastros e bloqueios", to: "/marketing/bloqueios", perm: "marketing.bloqueios.ver|marketing.bloqueios.editar" },
    ] },
  ] },
  { id: "relatorios", label: "Relatórios", icon: ChartLine, grupos: [
    { itens: [
      { label: "Todos os relatórios", to: "/relatorios", perm: RELATORIOS_ALGUM },
    ] },
    { titulo: "Por assunto", itens: [
      { label: "Vendas", nome: "Relatórios de vendas", to: "/relatorios/vendas", perm: "relatorios.vendas.ver" },
      { label: "Estoque", nome: "Relatórios de estoque", to: "/relatorios/estoque", perm: "relatorios.estoque.ver" },
      { label: "Financeiro", nome: "Relatórios do financeiro", to: "/relatorios/financeiro", perm: "relatorios.financeiro.ver" },
      { label: "Fiscal", nome: "Relatórios do fiscal", to: "/relatorios/fiscal", perm: "relatorios.fiscal.ver" },
      { label: "Cadastros", nome: "Relatórios de cadastros", to: "/relatorios/cadastros", perm: "relatorios.cadastros.ver" },
    ] },
    { titulo: "Análises", itens: [
      { label: "Retorno sobre investimento", to: "/relatorios/roi", perm: "relatorios.custos.ver", tambem: "relatorios.vendas.ver|relatorios.estoque.ver", busca: "roi" },
      { label: "Personalizados", nome: "Relatórios personalizados", to: "/relatorios/personalizados", perm: "relatorios.cadastros.ver|relatorios.vendas.ver|relatorios.estoque.ver|relatorios.financeiro.ver" },
      { label: "Agendados", nome: "Relatórios agendados", to: "/relatorios/agendados", perm: `${RELATORIOS_ALGUM}|relatorios.personalizados.editar`, busca: "envios agendados por e-mail" },
    ] },
  ] },
  { id: "config", label: "Configurações", icon: GearSix, sep: true, rotas: ["/plataforma"], grupos: [
    { titulo: "Empresa", itens: [
      { label: "Central de configurações", to: "/configuracoes" },
      { label: "Dados da empresa", to: "/configuracoes/empresa", perm: "config.empresa" },
      { label: "Lojas", to: "/configuracoes/lojas", perm: "config.lojas", busca: "filiais" },
      { label: "Marca da empresa", to: "/configuracoes/marca", perm: "config.empresa", busca: "logomarca" },
      { label: "Plano e teste", to: "/plano", busca: "assinatura" },
    ] },
    { titulo: "Usuários e acessos", itens: [
      { label: "Grupos de acesso", to: "/configuracoes/grupos", perm: "config.grupos", busca: "permissões usuários pessoas e acesso" },
      { label: "Equipes", to: "/configuracoes/equipes", perm: "config.equipes.ver|config.equipes" },
      { label: "Delegação de acesso", to: "/configuracoes/delegacoes" },
      { label: "Segurança", to: "/configuracoes/seguranca", perm: "config.seguranca|config.grupos", busca: "sessões aparelhos" },
      { label: "Central de registros", to: "/configuracoes/registros", perm: "config.seguranca|config.registros.ver", busca: "auditoria histórico quem alterou" },
      { label: "Logs do sistema", to: "/relatorios/logs", perm: "relatorios.logs.ver", busca: "auditoria" },
    ] },
    { titulo: "Financeiro e aprovações", itens: [
      { label: "Condições de pagamento", to: "/configuracoes/condicoes-pagamento", perm: "financeiro.auxiliares.ver", busca: "dinheiro e aprovações" },
      { label: "Cobrança", to: "/configuracoes/cobranca", perm: "config.cobranca" },
      { label: "Crédito pré-autorizado", to: "/configuracoes/credito-preautorizado", perm: "alcada.ver|alcada.aprovar|config.grupos" },
      { label: "Alçada de compra e pagamento", to: "/configuracoes/alcada", perm: "config.alcada", busca: "aprovações" },
      { label: "Fechamento de período", to: "/configuracoes/fechamento", perm: "config.fechamento|config.fechamento.excecao" },
    ] },
    { titulo: "Mensagens e avisos", itens: [
      { label: "E-mails", to: "/configuracoes/emails", perm: "config.email", busca: "smtp servidor de e-mail" },
      { label: "Canais de mensagem", to: "/configuracoes/canais-mensagem", perm: "config.canais|config.canais.ver", busca: "whatsapp telegram" },
      { label: "Avisos por e-mail", to: "/configuracoes/avisos-email", perm: "config.avisos" },
      { label: "Resumo diário", to: "/configuracoes/resumo-diario", perm: "config.ia" },
      { label: "Satisfação pós-venda", to: "/configuracoes/satisfacao", perm: "config.satisfacao" },
    ] },
    { titulo: "Conexões", itens: [
      { label: "Integrações", to: "/configuracoes/integracoes", perm: "integracoes.ver", busca: "conectores" },
      { label: "Aplicativos conectados", to: "/configuracoes/aplicativos", busca: "oauth" },
      { label: "Chaves de API (MCP)", to: "/configuracoes/chaves-api", perm: "config.chaves_api" },
      { label: "Aprovações de agentes", to: "/configuracoes/aprovacoes-mcp", perm: "mcp.aprovacoes.ver|mcp.aprovar|config.mcp|alcada.aprovar" },
      { label: "Webhooks", to: "/configuracoes/webhooks", perm: "config.webhooks" },
    ] },
    { titulo: "Sistema", itens: [
      { label: "Gerais", nome: "Configurações gerais", to: "/configuracoes/gerais", perm: "config.gerais" },
      { label: "Numerações", to: "/configuracoes/numeracoes" },
      { label: "Migrar do GestãoClick", to: "/configuracoes/migracao-gestaoclick", perm: "migracao.executar", busca: "importar dados" },
    ] },
  ] },
];

export const nomesEmBreve: Record<string, { nome: string; etapa: string }> = {
  trocas: { nome: "Trocas e devoluções", etapa: "Etapa 3.3" },
  "vale-compras": { nome: "Vale-compras", etapa: "Etapa 3.3" },
  financeiro: { nome: "Financeiro", etapa: "Etapa 4" },
  boletos: { nome: "Boletos (remessa e retorno)", etapa: "Etapa 4 (F-06)" },
  "importar-lancamentos": { nome: "Importar lançamentos por planilha", etapa: "Etapa 4" },
  "ajustar-em-massa": { nome: "Ajustar lançamentos em massa", etapa: "Etapa 4" },
  fiscal: { nome: "Fiscal", etapa: "Etapa 5" },
  relatorios: { nome: "Relatórios", etapa: "Etapa 9" },
};
