import {
  AddressBook, ArrowsLeftRight, Bank, Barcode, Cake, CalendarBlank, ChartLineUp, Coins, CreditCard, FileText, Funnel, HandCoins, IdentificationBadge,
  Lightning, Package, Smiley, Receipt, ShoppingCart, SquaresFour, Storefront, Target, TrendUp, UserMinus, Users, Wallet, Warning, WarningCircle, type Icon,
} from "@phosphor-icons/react";

// Ícone do cabeçalho do widget num quadrado com o tom da série (RV-05; decisão em PENDENCIAS: com ícones, como na prévia).
// Tons: c1 azul, ac laranja, c3 roxo, c4 verde-azulado, pe vermelho (alerta). Só decoração: o título já diz o que é.
type Tom = "c1" | "ac" | "c3" | "c4" | "pe";
const POR_TIPO: Record<string, [Icon, Tom]> = {
  kpi_faturamento: [TrendUp, "c1"], kpi_vendas: [ShoppingCart, "ac"], kpi_ticket: [Receipt, "c3"], kpi_lucro: [ChartLineUp, "c4"], kpi_roi_campanhas: [ChartLineUp, "c4"], kpi_nps: [Smiley, "c4"],
  kpi_comissao: [HandCoins, "c3"], kpi_receber: [Wallet, "c1"], kpi_pagar: [Wallet, "ac"], kpi_saldo_contas: [Bank, "c4"],
  kpi_capital_giro: [Coins, "c1"], kpi_capital_parado: [Coins, "c3"], kpi_inativos: [UserMinus, "c3"], kpi_carteira_risco: [UserMinus, "c3"], kpi_atraso: [Warning, "pe"],
  vendas_tempo: [TrendUp, "c1"], faturamento_loja: [Storefront, "ac"], produtos_top: [Package, "c1"], clientes_top: [Users, "c3"],
  vendedores_comissao: [IdentificationBadge, "c4"], saldo_conta: [Bank, "c4"], vendas_dia_semana: [CalendarBlank, "c1"],
  formas_pagamento: [CreditCard, "c3"], notas_situacao: [FileText, "c1"], funil: [Funnel, "c3"], contas_vencer: [Wallet, "pe"], aging_financeiro: [Warning, "ac"], despesas_recorrentes: [Coins, "ac"],
  fluxo_projetado: [ArrowsLeftRight, "c4"], boletos: [Barcode, "ac"], estoque_alerta: [WarningCircle, "pe"], aniversariantes: [Cake, "ac"], agenda_hoje: [CalendarBlank, "ac"], obrigacoes_proximas: [FileText, "c3"],
  cadastros: [AddressBook, "c1"], atalhos: [Lightning, "ac"], metas: [Target, "ac"],
  crm_pipeline: [Funnel, "c1"], crm_funil: [Funnel, "c3"], crm_perdas: [Funnel, "pe"], crm_previsao: [TrendUp, "c4"],
};
const POR_CATEGORIA: Record<string, [Icon, Tom]> = {
  Vendas: [TrendUp, "c1"], Financeiro: [Wallet, "c4"], Estoque: [Package, "c1"], Fiscal: [FileText, "c3"], Cadastros: [AddressBook, "c1"],
};

export function IconeWidget({ tipo, categoria }: { tipo: string; categoria: string }) {
  const [Ic, tom] = POR_TIPO[tipo] ?? POR_CATEGORIA[categoria] ?? [SquaresFour, "c1"];
  return <span className={`pn-wi t-${tom}`} aria-hidden="true"><Ic className="ic" weight="bold" /></span>;
}
