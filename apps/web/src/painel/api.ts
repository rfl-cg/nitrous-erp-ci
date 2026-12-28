// A única porta entre a tela do Painel e o servidor (cliente gerado do OpenAPI). Os widgets recebem os dados já
// convertidos por `adaptar.ts`.
import { api } from "../lib/session";
import { adaptarDados, adaptarImplantacao, adaptarWidget, opcao } from "./adaptar";
import { VISUAL, type DadoWidget, type Filtros, type ItemLayout, type Layout, type LayoutsResposta, type Modelo, type WidgetDef } from "./tipos";

export type PedidoWidget = { uid: string; tipo: string; opcoes: ItemLayout["opcoes"] };

type Bruto = Record<string, any>;
const itens = (l: Bruto[]): ItemLayout[] => (l ?? []).map((i) => ({ uid: i.uid, tipo: i.tipo, tamanho: i.tamanho, opcoes: i.opcoes ?? {} }));
const layout = (l: Bruto): Layout => ({ id: l.id, nome: l.nome, padrao: !!l.padrao, itens: itens(l.itens) });

export const painelApi = {
  async catalogo(): Promise<WidgetDef[]> {
    const r = (await api.call(api.client.GET("/painel/catalogo"))) as Bruto;
    return (r.widgets ?? []).filter((w: Bruto) => Object.hasOwn(VISUAL, w.tipo)).map(adaptarWidget);
  },

  /** Checklist de implantação (sempre fresco: é lido ao abrir o Painel e ao voltar para a aba). */
  async implantacao() {
    return adaptarImplantacao((await api.call(api.client.GET("/painel/implantacao"))) as Bruto);
  },

  /** «Marcar como revisado» (plano de contas e formas de pagamento, que já vêm prontos). */
  async revisarPasso(passo: string) {
    return adaptarImplantacao((await api.call(api.client.POST("/painel/implantacao/{passo}/revisar", { params: { path: { passo: passo as never } } }))) as Bruto);
  },

  /** Uma ida ao servidor para todos os widgets; um widget com erro não derruba os outros. */
  async dados(f: Filtros, widgets: PedidoWidget[], defs: Map<string, WidgetDef>): Promise<Record<string, DadoWidget>> {
    const r = (await api.call(api.client.POST("/painel/dados", { body: { de: f.de, ate: f.ate, comparar: f.comparar, lojas: f.lojas, widgets } as never }))) as Record<string, Bruto>;
    const out: Record<string, DadoWidget> = {};
    for (const w of widgets) {
      const x = r[w.uid], def = defs.get(w.tipo);
      if (!x || !def) { out[w.uid] = { status: "erro", erro: "Sem resposta" }; continue; }
      if (x.status !== "ok") { out[w.uid] = { status: x.status, erro: x.mensagem }; continue; }
      try {
        const op = opcao(def, w.opcoes, "comparar");
        const comparar = op && op !== "herdar" ? op : f.comparar;
        out[w.uid] = { status: "ok", dados: adaptarDados(def, w, x.dados ?? {}, comparar, x.escopo === "proprio") };
      } catch (e) {
        out[w.uid] = { status: "erro", erro: (e as Error).message };
      }
    }
    return out;
  },

  async layouts(): Promise<LayoutsResposta> {
    const [l, m, i] = (await Promise.all([api.call(api.client.GET("/painel/layouts")), api.call(api.client.GET("/painel/modelos")), api.call(api.client.GET("/painel/inicial"))])) as Bruto[];
    const layouts: Layout[] = (l.items ?? []).map(layout);
    const modelos: Modelo[] = (m.modelos ?? []).map((x: Bruto) => ({ id: x.id, nome: x.nome, descricao: x.descricao, itens: itens(x.itens), ocultos: x.ocultos ?? 0 }));
    return { layouts, modelos, padrao: layouts.find((x) => x.padrao)?.id ?? null, inicial: i.origem === "layout" ? `meu:${i.layout_id}` : `modelo:${i.modelo_id}` };
  },
  async criarLayout(nome: string, its: ItemLayout[], padrao: boolean): Promise<Layout> {
    return layout((await api.call(api.client.POST("/painel/layouts", { body: { nome, itens: its, padrao } as never }))) as Bruto);
  },
  async atualizarLayout(id: string, nome: string, its: ItemLayout[]): Promise<Layout> {
    return layout((await api.call(api.client.PUT("/painel/layouts/{id}", { params: { path: { id } }, body: { nome, itens: its } as never }))) as Bruto);
  },
  async excluirLayout(id: string): Promise<void> {
    await api.call(api.client.DELETE("/painel/layouts/{id}", { params: { path: { id } } }));
  },
  async definirPadrao(id: string, padrao: boolean): Promise<void> {
    if (padrao) await api.call(api.client.POST("/painel/layouts/{id}/padrao", { params: { path: { id } } }));
    else await api.call(api.client.DELETE("/painel/layouts/{id}/padrao", { params: { path: { id } } }));
  },
};
