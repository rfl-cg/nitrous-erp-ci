// UX-45/UX-48: o nome de cada consulta de apoio como a faixa de erro o diz («Não foi possível carregar o plano de contas e as lojas.»).
// Fica num módulo só para o financeiro, as vendas e o resto da casa falarem igual (regra 8): `<ErroApoio consultas={[[lojas, OQUE.lojas]]} />`.
export const OQUE = {
  // financeiro
  plano: "o plano de contas",
  contas: "as contas bancárias",
  formas: "as formas de pagamento",
  centros: "os centros de custo",
  situacoes: "as situações",
  categorias: "as categorias do DRE",
  rateio: "as tabelas de rateio",
  lojas: "as lojas",
  // estoque
  grupos: "os grupos de produtos",
  extras: "os campos extras",
  embalagens: "as embalagens",
  casas: "as casas decimais",
  // vendas
  canais: "os canais de venda",
  motivosPerda: "os motivos de perda",
  configVendas: "as configurações de vendas",
  vendedores: "os vendedores",
  ajustesRotas: "os ajustes das rotas",
  // itens
  unidades: "as unidades",
  tabelas: "as tabelas de preço",
  grades: "as grades",
  // canais (UX-50)
  contasCanais: "as contas dos canais",
  canaisDisponiveis: "os canais disponíveis",
  totaisCanais: "os totais de anúncios e pedidos",
  // fiscal (UX-51)
  naturezasOperacao: "as naturezas de operação",
  gruposTrib: "os grupos de tributação",
  configFiscal: "a configuração fiscal da loja",
  intermediadores: "os intermediadores",
  vinculosPagamento: "os vínculos de pagamento",
  configNFSe: "a configuração da NFS-e",
  // resto da casa (UX-52)
  tiposEvento: "os tipos de evento",
  anexos: "os anexos",
  contaVenda: "a conta da venda",
  percentuaisLoja: "os percentuais da loja",
  gastoIA: "o gasto de IA de hoje",
  personalizados: "os relatórios personalizados",
  fontes: "as fontes dos relatórios",
  // marketing (UX-56)
  produtos: "os produtos",
  etiquetas: "as etiquetas",
  tagsProduto: "as tags de produto",
} as const;
