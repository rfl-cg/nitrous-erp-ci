import { uidNovo, type ItemLayout, type Opcoes, type Tamanho, type WidgetDef } from "../tipos";

// Operações puras sobre o rascunho do layout. A edição trabalha numa cópia: Cancelar descarta, Salvar grava de uma vez.
// Widgets ocultos por falta de permissão ficam onde estão: mover os pula (plano §7).

export const clonar = (a: ItemLayout[]): ItemLayout[] => a.map((i) => ({ ...i, opcoes: { ...i.opcoes } }));

/** Sobe (-1) ou desce (+1) um widget, pulando os ocultos. Devolve a mesma lista se não der para mover. */
export function moverPasso(itens: ItemLayout[], uid: string, dir: -1 | 1, visivel: (i: ItemLayout) => boolean): ItemLayout[] {
  const i = itens.findIndex((x) => x.uid === uid);
  if (i < 0) return itens;
  let j = i + dir;
  while (j >= 0 && j < itens.length && !visivel(itens[j])) j += dir;
  if (j < 0 || j >= itens.length) return itens;
  const out = itens.slice();
  const [x] = out.splice(i, 1);
  out.splice(j, 0, x);
  return out;
}

/** Põe `uid` logo antes de `antes` (ou no fim, se `antes` for nulo). */
export function moverAntes(itens: ItemLayout[], uid: string, antes: string | null): ItemLayout[] {
  if (uid === antes) return itens;
  const out = itens.filter((x) => x.uid !== uid);
  const item = itens.find((x) => x.uid === uid);
  if (!item) return itens;
  const k = antes === null ? -1 : out.findIndex((x) => x.uid === antes);
  if (k < 0) out.push(item);
  else out.splice(k, 0, item);
  const igual = out.every((x, n) => x === itens[n]);
  return igual ? itens : out;
}

export const mudarTamanho = (itens: ItemLayout[], uid: string, t: Tamanho) => itens.map((i) => (i.uid === uid ? { ...i, tamanho: t } : i));
export const mudarOpcoes = (itens: ItemLayout[], uid: string, o: Partial<Opcoes>) =>
  itens.map((i) => {
    if (i.uid !== uid) return i;
    const n = { ...i.opcoes };
    for (const [k, v] of Object.entries(o)) { if (v === undefined) delete n[k]; else n[k] = v; }
    return { ...i, opcoes: n };
  });
export const remover = (itens: ItemLayout[], uid: string) => itens.filter((i) => i.uid !== uid);
export const adicionar = (itens: ItemLayout[], def: WidgetDef): [ItemLayout[], ItemLayout] => {
  const novo: ItemLayout = { uid: uidNovo(), tipo: def.tipo, tamanho: def.tamanho_padrao, opcoes: {} };
  return [[...itens, novo], novo];
};

/** Há diferença que valha um «Descartar?» (tamanho, ordem, opções ou widgets)? */
export const mudou = (a: ItemLayout[], b: ItemLayout[]) =>
  JSON.stringify(a.map((i) => [i.tipo, i.tamanho, i.opcoes])) !== JSON.stringify(b.map((i) => [i.tipo, i.tamanho, i.opcoes]));
