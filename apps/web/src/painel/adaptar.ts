// Traduz as respostas da API do Painel (docs/modulos/dashboard-api.md) para o que os widgets desenham.
// Valores em dinheiro e quantidades chegam como texto ("1234.50"); aqui viram número, uma vez só.
import { hojeEmpresa, iso } from "./periodo";
import type {
  DadosAgenda, DadosObrigacoes, DadosAniversariantes, DadosAtalhos, DadosBoletos, DadosCadastros, DadosEstoque, DadosFluxo, DadosFunil, DadosImplantacao, DadosKpi, DadosMetas, DadosRanking, DadosRosca, DadosSerie, DadosVencer,
  ItemLayout, Opcoes, Tamanho, WidgetDef,
} from "./tipos";
import { VISUAL } from "./tipos";
import { brl } from "../lib/format";
import { NOMES_DIA_SEMANA_CURTO, NOMES_MES_CURTO, dataCurta } from "../lib/datas.ts";
import { brlSemCentavos, numeroAte } from "../lib/numeros";

type Bruto = Record<string, any>;
const n = (s: unknown) => (s === undefined || s === null || s === "" ? 0 : Number(s));
const nn = (s: unknown) => (s === undefined || s === null || s === "" ? null : Number(s));
const DSEM = NOMES_DIA_SEMANA_CURTO;
const p2 = (v: number) => String(v).padStart(2, "0");
const dataLonga = (x: string) => { const [y, m, d] = x.split("-").map(Number); return `${DSEM[new Date(y, m - 1, d).getDay()]}, ${p2(d)}/${p2(m)}`; };
/** Chave do ponto da série (AAAA-MM-DD ou AAAA-MM) em texto para a dica. */
const rotuloPonto = (x: string) => (x?.length === 10 ? dataLonga(x) : x?.length === 7 ? `${NOMES_MES_CURTO[Number(x.slice(5, 7)) - 1]}/${x.slice(0, 4)}` : String(x ?? ""));
const diasAte = (data: string) => { const [y, m, d] = data.split("-").map(Number); return Math.round((+new Date(y, m - 1, d) - +hojeEmpresa()) / 864e5); };

// RV-05: o minigráfico padrão dos indicadores virou barras com o período atual em destaque; a linha continua como opção.
// O valor guardado nos layouts segue «area» (layouts salvos não mudam); o catálogo da API mostra «Barras».

export function adaptarWidget(w: Bruto): WidgetDef {
  return {
    tipo: w.tipo, nome: w.nome, descricao: w.descricao, categoria: w.grupo, tamanhos: w.tamanhos as Tamanho[], tamanho_padrao: w.tamanho_padrao as Tamanho,
    opcoes: (w.opcoes ?? []).map((o: Bruto) => ({ id: o.id, rotulo: o.rotulo, tipo: o.tipo, valores: (o.valores ?? []), padrao: o.padrao ?? "", minimo: o.minimo ?? 0, maximo: o.maximo ?? 0 })),
    origem: w.origem, rota: w.rota || null, permitido: !!w.liberado, permissao_faltante: w.permissao_faltante || undefined,
  };
}

/** Valor da opção do widget: o escolhido ou o padrão do catálogo. */
export const opcao = (def: WidgetDef | undefined, op: Opcoes, id: string) => op[id] ?? def?.opcoes.find((o) => o.id === id)?.padrao ?? "";

const TOM_NOTAS: Record<string, string> = { Autorizadas: "ok", Rascunho: "outros", Rejeitadas: "perigo", Canceladas: "aviso", Denegadas: "aviso", Inutilizadas: "outros", Enviando: "info" };

/** Checklist de implantação (YT-09): o mesmo formato vem do widget e do endpoint próprio. */
export const adaptarImplantacao = (d: Bruto): DadosImplantacao => ({ passos: d.passos ?? [], feitos: n(d.feitos), total: n(d.total), completo: !!d.completo });

/** Converte o `dados` de um widget. `comparar` é a comparação efetiva (a do widget ou a do painel). */
export function adaptarDados(def: WidgetDef, item: Pick<ItemLayout, "opcoes">, d: Bruto, comparar: string, escopoProprio: boolean): unknown {
  const rota = def.rota || undefined;
  const hoje = iso(hojeEmpresa());
  const nomeAnt = comparar === "ano_passado" ? `Mesmo período de ${hojeEmpresa().getFullYear() - 1}` : "Período anterior";
  switch (VISUAL[def.tipo]) {
    case "kpi": {
      const k: DadosKpi = {
        valor: n(d.valor), semValor: (def.tipo === "kpi_roi_campanhas" || def.tipo === "kpi_nps") && nn(d.valor) === null, anterior: nn(d.anterior), sub: d.detalhe || undefined, serie: (d.serie ?? []).map((p: Bruto) => n(p.y)), serieRotulos: (d.serie ?? []).map((p: Bruto) => rotuloPonto(p.x)),
        componentes: d.componentes?.map((c: Bruto) => ({ rotulo: c.rotulo, valor: n(c.valor), detalhe: c.detalhe, rota: c.rota })),
        lucro: def.tipo === "kpi_lucro" && d.detalhe ? { venda: n(d.venda), custo: n(d.custo), markup: nn(d.markup_pct), margem: nn(d.margem_venda_pct) } : undefined,
        inativos: d.inativos ? { dias: n(d.inativos.dias), taxa: n(d.inativos.taxa), variacao: nn(d.inativos.variacao_pp), perdido: n(d.inativos.perdido) } : undefined,
        formato: d.formato === "numero" ? "int" : d.formato === "percentual" ? "pct" : def.tipo === "kpi_ticket" || def.tipo === "kpi_comissao" || def.tipo === "kpi_capital_giro" || def.tipo === "kpi_capital_parado" ? "brl2" : "brl",
        sub_perigo: def.tipo === "kpi_receber" || def.tipo === "kpi_atraso", inverter: def.tipo === "kpi_pagar" || def.tipo === "kpi_atraso",
      };
      return k;
    }
    case "serie": {
      const pts: Bruto[] = d.pontos ?? [];
      const temAnt = pts.some((p) => p.anterior !== undefined && p.anterior !== "");
      const r: DadosSerie = {
        rotulos: pts.map((p) => p.rotulo), dicas: pts.map((p) => (d.agrupamento === "dia" ? dataLonga(p.x) : p.rotulo)),
        atual: pts.map((p) => n(p.valor)), anterior: temAnt ? pts.map((p) => n(p.anterior)) : null,
        formato: d.formato === "numero" ? "int" : "brl", nome: opcao(def, item.opcoes, "metrica") === "vendas" ? "Vendas" : "Faturamento", nome_anterior: nomeAnt,
      };
      return r;
    }
    case "semana": {
      const r: DadosRanking = { formato: d.formato === "numero" ? "int" : "brl", coluna: opcao(def, item.opcoes, "metrica") === "vendas" ? "Vendas" : "Faturamento", linhas: (d.pontos ?? []).map((p: Bruto) => ({ nome: p.rotulo, valor: n(p.valor) })) };
      return r;
    }
    case "rosca": {
      const itens = (d.itens ?? []).map((i: Bruto) => ({ rotulo: i.rotulo, valor: n(i.valor), tom: def.tipo === "notas_situacao" ? (TOM_NOTAS[i.rotulo] ?? "outros") : /^Outr/.test(i.rotulo) ? "outros" : null, rota }));
      const total = d.total ? n(d.total) : itens.reduce((s: number, i: { valor: number }) => s + i.valor, 0);
      const r: DadosRosca = { itens, total, formato: d.formato === "numero" ? "int" : "brl" };
      return r;
    }
    case "boletos": {
      const r: DadosBoletos = { itens: (d.itens ?? []).map((i: Bruto) => ({ id: i.id, rotulo: i.rotulo, qtd: n(i.valor), soma: n(i.secundario) })) };
      return r;
    }
    case "barras": {
      const dinheiro = d.formato !== "numero";
      const metrica = opcao(def, item.opcoes, "metrica");
      // Por tipo de widget: o texto sob cada barra, o nome da coluna (vista em tabela) e o aviso do rodapé.
      const POR_TIPO: Record<string, { sub?: (x: Bruto) => string | undefined; coluna?: string; aviso?: string }> = {
        produtos_top: { sub: (x) => (dinheiro ? `${numeroAte(n(x.secundario), 3)} ${n(x.secundario) === 1 ? "vendido" : "vendidos"}` : brl(n(x.secundario))) },
        clientes_top: { sub: (x) => (dinheiro ? `${n(x.secundario)} vendas` : brl(n(x.secundario))) },
        aging_financeiro: { sub: (x) => `${x.secundario.replace(/^(\d+)\.(\d+)%/, "$1,$2%")} títulos`, coluna: "Saldo" },
        vendedores_comissao: { sub: (x) => `sobre ${brlSemCentavos(n(x.secundario))} em vendas`, coluna: "Comissão", aviso: escopoProprio ? "Sem a permissão de ver todas, é exibida apenas a sua comissão." : undefined },
        saldo_conta: { coluna: "Saldo" },
        despesas_recorrentes: { sub: (x) => String(x.secundario), coluna: "Média mensal", aviso: d.aviso || undefined },
      };
      const cfg = POR_TIPO[def.tipo] ?? {};
      const sec = (x: Bruto) => (x.secundario ? cfg.sub?.(x) : undefined);
      if (def.tipo === "faturamento_loja") {
        const r: DadosRanking = { formato: "brl", coluna: "Valor", linhas: (d.pontos ?? []).map((p: Bruto) => ({ nome: p.rotulo, valor: n(p.valor), rota, variacao: p.anterior && n(p.anterior) ? ((n(p.valor) - n(p.anterior)) / n(p.anterior)) * 100 : null })) };
        return r;
      }
      const r: DadosRanking = {
        formato: dinheiro ? "brl" : "int", coluna: cfg.coluna ?? (metrica === "quantidade" ? "Quantidade" : metrica === "lucro" ? "Lucro" : "Valor"),
        linhas: (d.itens ?? []).map((i: Bruto) => ({ nome: i.rotulo, valor: n(i.valor), sub: sec(i), rota, ...(def.tipo === "produtos_top" ? { foto: i.foto_id ?? null } : {}) })),
        total: d.total ? n(d.total) : undefined,
        aviso: cfg.aviso,
      };
      if (def.tipo !== "saldo_conta" && def.tipo !== "aging_financeiro") r.total = undefined;
      return r;
    }
    case "funil": {
      const r: DadosFunil = { etapas: (d.etapas ?? []).map((e: Bruto) => ({ rotulo: e.rotulo, n: n(e.quantidade) })), recusados: n(d.recusados?.quantidade), vencidos: n(d.vencidos?.quantidade) };
      return r;
    }
    case "fluxo": {
      const dias: Bruto[] = d.dias ?? [];
      const r: DadosFluxo = { rotulos: dias.map((x) => dataCurta(x.data)), dicas: dias.map((x) => dataLonga(x.data)), entradas: dias.map((x) => n(x.entradas)), saidas: dias.map((x) => n(x.saidas)), saldo: dias.map((x) => n(x.saldo)), horizonte: dias.length };
      return r;
    }
    case "vencer": {
      const r: DadosVencer = {
        lado: opcao(def, item.opcoes, "lado") === "pagar" ? "pagar" : "receber", aba: opcao(def, item.opcoes, "aba"), total: n(d.total), soma: n(d.soma),
        itens: (d.itens ?? []).map((i: Bruto) => ({ descricao: i.subtitulo ? `${i.titulo} · ${i.subtitulo}` : i.titulo, dias: i.data ? diasAte(i.data) : 0, valor: n(i.valor) })),
      };
      return r;
    }
    case "estoque": {
      const r: DadosEstoque = { lista: opcao(def, item.opcoes, "lista"), total: n(d.total), itens: (d.itens ?? []).map((i: Bruto) => ({ nome: i.titulo, foto: i.foto_id ?? null, atual: n(i.valor), minimo: n(String(i.subtitulo ?? "").replace(/[^0-9.]/g, "")) })) };
      return r;
    }
    case "aniversariantes": {
      const r: DadosAniversariantes = { itens: (d.itens ?? []).map((i: Bruto) => ({ nome: i.titulo, quando: i.data ? dataCurta(i.data) : "", hoje: i.data === hoje })) };
      return r;
    }
    case "agenda": {
      const r: DadosAgenda = { itens: (d.itens ?? []).map((i: Bruto) => ({ titulo: i.titulo, sub: i.subtitulo ?? "", hora: i.valor ?? "", camada: i.situacao ?? "" })), total: n(d.total), atrasados: n(d.atrasados), tarefas: n(d.tarefas), retornos: n(d.retornos) };
      return r;
    }
    case "versiculo": return d.itens[0];
    case "obrigacoes": {
      const r: DadosObrigacoes = { itens: (d.itens ?? []).map((i: Bruto) => ({ titulo: i.titulo, sub: i.subtitulo ?? "", data: i.data ?? "" })), total: n(d.total) };
      return r;
    }
    case "cadastros": {
      const r: DadosCadastros = { clientes: nn(d.clientes), fornecedores: nn(d.fornecedores), funcionarios: nn(d.funcionarios) };
      return r;
    }
    case "metas": {
      const r: DadosMetas = {
        mes: d.mes ?? "", diasMes: n(d.dias_mes), diasPassados: n(d.dias_passados), esperadoPct: n(d.esperado_pct),
        linhas: (d.linhas ?? []).map((l: Bruto) => ({
          id: l.id ?? "", tipo: l.tipo, rotulo: l.rotulo, sub: l.subtitulo || undefined, meta: n(l.meta), realizado: n(l.realizado), pct: n(l.pct), esperado: n(l.esperado),
          situacao: l.situacao, comissao: nn(l.comissao), faltaPorDia: nn(l.falta_por_dia),
        })),
      };
      return r;
    }
    case "implantacao":
      return adaptarImplantacao(d);
    case "atalhos": {
      const r: DadosAtalhos = { atalhos: d.atalhos ?? [] };
      return r;
    }
    default:
      return d;
  }
}
