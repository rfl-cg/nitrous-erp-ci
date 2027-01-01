// Contrato do Painel no lado do web (docs/modulos/dashboard-plano.md §5). Tudo o que a tela sabe do servidor passa por
// `api.ts`; trocar o adaptador pelo cliente gerado não muda nada daqui para cima.
import type { Formato } from "./graficos";

export type Tamanho = "S" | "M" | "L";
export const TAMANHOS: Tamanho[] = ["S", "M", "L"];
export const NOME_TAMANHO: Record<Tamanho, string> = { S: "Pequeno", M: "Médio", L: "Grande" };

/** Opções de um widget: chave → valor em texto, como a API guarda (ids vêm do catálogo; ausente = padrão). */
export type Opcoes = Record<string, string>;

export type ItemLayout = { uid: string; tipo: string; tamanho: Tamanho; opcoes: Opcoes };

export type OpcaoDef = { id: string; rotulo: string; tipo: "escolha" | "inteiro" | "data"; valores: { valor: string; rotulo: string }[]; padrao: string; minimo: number; maximo: number };

export type WidgetDef = {
  tipo: string;
  nome: string;
  descricao: string;
  categoria: string;
  tamanhos: Tamanho[];
  tamanho_padrao: Tamanho;
  opcoes: OpcaoDef[];
  origem: string;
  /** Rota de origem (drill-down do «Abrir»); vazio = sem. */
  rota?: string | null;
  permitido: boolean;
  /** Para os bloqueados: a permissão que falta. */
  permissao_faltante?: string;
};

export type Comparacao = "anterior" | "ano_passado" | "nenhum";
export type Filtros = { de: string; ate: string; comparar: Comparacao; lojas: string[] };

export type DadoWidget = { status: "ok" | "proibido" | "erro"; dados?: unknown; erro?: string };

export type Layout = { id: string; nome: string; itens: ItemLayout[]; padrao: boolean };
export type Modelo = { id: string; nome: string; descricao?: string; itens: ItemLayout[]; ocultos: number };
export type LayoutsResposta = { layouts: Layout[]; modelos: Modelo[]; padrao: string | null; /** layout inicial segundo a API: "meu:ID" ou "modelo:ID" */ inicial: string };

// ---------- Forma dos dados de cada tipo de widget ----------
export type DadosKpi = { valor: number; semValor?: boolean; formato: Formato; anterior?: number | null; sub?: string; sub_perigo?: boolean; serie?: number[]; /** rótulo de cada ponto da série (dica do minigráfico) */ serieRotulos?: string[]; inverter?: boolean; componentes?: { rotulo: string; valor: number; detalhe?: string; rota?: string }[]; lucro?: { venda: number; custo: number; markup: number | null; margem: number | null }; inativos?: { dias: number; taxa: number; variacao?: number | null; perdido: number } };
export type DadosSerie = { rotulos: string[]; dicas: string[]; atual: number[]; anterior?: number[] | null; formato: Formato; nome: string; nome_anterior?: string };
/** `foto` só existe no ranking de produtos (`null` = produto sem foto). */
export type LinhaRanking = { nome: string; valor: number; sub?: string; variacao?: number | null; rota?: string; foto?: string | null };
export type DadosRanking = { linhas: LinhaRanking[]; formato: Formato; coluna: string; aviso?: string; total?: number };
export type DadosRosca = { itens: { rotulo: string; valor: number; tom?: string | null; rota?: string }[]; total: number; formato: Formato; centro?: string };
export type DadosFunil = { etapas: { rotulo: string; n: number }[]; recusados: number; vencidos: number };
export type ItemVencer = { descricao: string; dias: number; valor: number };
export type DadosVencer = { lado: "receber" | "pagar"; aba: string; itens: ItemVencer[]; total: number; soma: number };
export type DadosFluxo = { rotulos: string[]; dicas: string[]; entradas: number[]; saidas: number[]; saldo: number[]; horizonte: number };
export type DadosBoletos = { itens: { id: string; rotulo: string; qtd: number; soma: number }[] };
export type DadosEstoque = { lista: string; total: number; itens: { nome: string; foto: string | null; atual: number; minimo: number }[] };
export type DadosAgenda = { itens: { titulo: string; sub: string; hora: string; camada: string }[]; total: number; atrasados: number; tarefas: number; retornos: number };
export type DadosObrigacoes = { itens: { titulo: string; sub: string; data: string }[]; total: number };
export type DadosAniversariantes = { itens: { nome: string; quando: string; hoje: boolean }[] };
export type DadosCadastros = { clientes: number | null; fornecedores: number | null; funcionarios: number | null };
export type LinhaMeta = {
  id: string; tipo: "empresa" | "loja" | "vendedor"; rotulo: string; sub?: string; meta: number; realizado: number; pct: number; esperado: number;
  situacao: "atingida" | "no_ritmo" | "abaixo"; comissao?: number | null; faltaPorDia?: number | null;
};
export type DadosMetas = { mes: string; diasMes: number; diasPassados: number; esperadoPct: number; linhas: LinhaMeta[] };
export type DadosAtalhos = { atalhos: { id: string; rotulo: string; rota: string }[] };
export type PassoImplantacao = { id: string; area: string; titulo: string; criterio: string; feito: boolean; rota: string; revisavel?: boolean };
export type DadosImplantacao = { passos: PassoImplantacao[]; feitos: number; total: number; completo: boolean };

/** Quem pode ver o quê aparece no catálogo; o widget só desenha o que o servidor devolveu. */
export type Visual = "versiculo" | "kpi" | "serie" | "barras" | "semana" | "rosca" | "funil" | "vencer" | "fluxo" | "boletos" | "estoque" | "aniversariantes" | "agenda" | "obrigacoes" | "cadastros" | "atalhos" | "metas" | "implantacao";

export const VISUAL: Record<string, Visual> = {
  kpi_faturamento: "kpi", kpi_vendas: "kpi", kpi_ticket: "kpi", kpi_lucro: "kpi", kpi_roi_campanhas: "kpi", kpi_nps: "kpi", kpi_comissao: "kpi", kpi_receber: "kpi", kpi_pagar: "kpi", kpi_saldo_contas: "kpi", kpi_capital_giro: "kpi", kpi_capital_parado: "kpi", kpi_inativos: "kpi", kpi_carteira_risco: "kpi", kpi_atraso: "kpi",
  vendas_tempo: "serie", faturamento_loja: "barras", produtos_top: "barras", clientes_top: "barras", vendedores_comissao: "barras", saldo_conta: "barras", aging_financeiro: "barras", despesas_recorrentes: "barras",
  vendas_dia_semana: "semana", formas_pagamento: "rosca", notas_situacao: "rosca", funil: "funil", contas_vencer: "vencer", fluxo_projetado: "fluxo", boletos: "boletos", estoque_alerta: "estoque",
  versiculo: "versiculo", aniversariantes: "aniversariantes", agenda_hoje: "agenda", obrigacoes_proximas: "obrigacoes", cadastros: "cadastros", atalhos: "atalhos", metas: "metas", implantacao: "implantacao",
};

export const CATEGORIAS = ["Vendas", "Financeiro", "Estoque", "Fiscal", "Cadastros", "Agenda", "Geral"];

export const uidNovo = () => "w" + Math.random().toString(36).slice(2, 8);

const ROTULOS_PERMISSAO: Record<string, string> = {
  "relatorios.vendas.ver": "Ver os relatórios de vendas", "vendas.vendas.ver": "Ver vendas", "relatorios.custos.ver": "Ver custo, lucro e margem",
  "vendas.comissoes.ver": "Ver a própria comissão", "vendas.comissoes.todos": "Ver as comissões de todos", "financeiro.receber.ver": "Ver contas a receber",
  "financeiro.pagar.ver": "Ver contas a pagar", "relatorios.financeiro.ver": "Ver os relatórios financeiros", "financeiro.relatorios.ver": "Ver a DRE e o fluxo de caixa", "financeiro.boletos.ver": "Ver boletos",
  "vendas.orcamentos.ver": "Ver orçamentos", "vendas.metas.ver": "Ver as metas de venda", "cadastros.clientes.ver": "Ver clientes", "relatorios.estoque.ver": "Ver os relatórios de estoque",
  "itens.produtos.ver": "Ver produtos", "itens.produtos.editar": "Editar produtos", "fiscal.notas.ver": "Ver notas fiscais", "fiscal.nfse.ver": "Ver notas de serviço",
};
/** Texto para a pessoa a partir da chave da permissão («a|b» = qualquer uma). */
export const rotuloPermissao = (chave: string) => chave.split("|").map((c) => ROTULOS_PERMISSAO[c] ?? c).join(" ou ");
