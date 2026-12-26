// A consulta de catálogo do campo aplicada à lista local (TEST-91): busca por todas as palavras, grupo, saldo, «para o cliente» e página.
// Sem `session` nem IndexedDB, para carregar no Node (teste de unidade). Saiu de `catalogo-local.ts` sem mudar nada; ele a reexporta.
import type { Schemas } from "@nitrous/api-client";
import type { Escopo } from "../../lib/offline/armazem";
import type { MetaCatalogo } from "../../lib/offline/catalogo";
import { palavrasDe, plano } from "./busca";
import { alternativasDoAparelho, saldoVendavel } from "./alternativas-regras.ts";
import { hojeISO } from "../../lib/datas.ts";

type Item = Schemas["CampoItem"];
export type ConsultaCampo = { q?: string; grupo_id?: string; com_estoque?: boolean; como_vendedor?: boolean; para_cliente?: boolean; page?: number; per_page?: number; ids?: string };

/** O nome do grupo dos itens sem grupo, o mesmo que o servidor devolve (vendas/campo.go). */
export const SEM_GRUPO = "Sem grupo";

const colador = new Intl.Collator("pt-BR", { sensitivity: "base" });
export const ordemNome = (a: string, b: string) => colador.compare(a, b);

// A lista inteira em ordem de nome, feita uma vez por carga do catálogo (a ordem de cada consulta é a dela filtrada).
const ordenadas = new WeakMap<Item[], Item[]>();
export const emOrdem = (todos: Item[]) => {
  let o = ordenadas.get(todos);
  if (!o) ordenadas.set(todos, (o = [...todos].sort((a, b) => ordemNome(a.nome, b.nome))));
  return o;
};

// O texto de busca de cada item, sem acento e em minúsculas, calculado uma vez (a cada tecla só se compara). Como o `buscaTexto` do servidor
// (itens/itens.go `buscaTexto`): nome, código, código de barras, NCM e marca (`busca_extra`, ROB-100) e, de cada variação, o nome, o código e o
// código de barras. O nome do grupo não entra (ROB-93). `busca_extra` ausente (cache de antes do campo): só o resto, até a próxima sincronia completa.
const textos = new WeakMap<Item, string>();
export const textoDe = (i: Item) => {
  let t = textos.get(i);
  if (t === undefined) {
    const variacoes = (i.variacoes ?? []).map((v) => [v.variacao, v.codigo, v.codigo_barras].filter(Boolean).join(" ")).join(" ");
    textos.set(i, (t = plano(`${i.nome} ${i.codigo} ${i.codigo_barras} ${variacoes}${i.busca_extra ? ` ${i.busca_extra}` : ""}`)));
  }
  return t;
};

// Os códigos de barras das embalagens do item e das variações, e o da própria variação, cada um inteiro: o servidor os compara com `=` (itens/lista.go:695).
const barrasDeEmbalagens = new WeakMap<Item, Set<string>>();
const embalagensDe = (i: Item) => {
  let s = barrasDeEmbalagens.get(i);
  if (!s) {
    s = new Set([...(i.embalagens ?? []), ...(i.variacoes ?? []).flatMap((v) => v.embalagens ?? [])].map((e) => e.codigo_barras).filter(Boolean));
    for (const v of i.variacoes ?? []) if (v.codigo_barras) s.add(v.codigo_barras);
    barrasDeEmbalagens.set(i, s);
  }
  return s;
};

/** O que o aparelho sabe da empresa e do catálogo para responder a consulta. `filtrar_estoque` ausente (cache de antes do campo) vale ligado, como o servidor (padrão). */
export type BaseCatalogo = { loja_id: string; visao_completa: boolean; sincronizado_em: string; filtrar_estoque?: boolean };

/** A base do filtro a partir do que o sincronismo guardou (o interruptor de estoque da empresa vai junto, UX-58). */
export const baseDoMeta = (e: Escopo, m: MetaCatalogo): BaseCatalogo => ({ loja_id: e.loja_id, visao_completa: m.visao_completa, sincronizado_em: m.sincronizado_em, filtrar_estoque: m.filtrar_estoque });

/** A consulta do servidor, aplicada à lista local: busca por todas as palavras (nome, código, código de barras, NCM, marca, variações) ou pelo barras inteiro de uma embalagem, grupo, saldo, página. */
export function filtrarCatalogo(todos: Item[], c: ConsultaCampo, base: BaseCatalogo): Schemas["CatalogoCampo"] {
  const palavras = palavrasDe(c.q ?? "");
  const inteiro = (c.q ?? "").trim();
  const casa = (i: Item) => {
    if (!palavras.length) return true;
    if (embalagensDe(i).has(inteiro)) return true; // o barras de uma embalagem acha o produto só inteiro, como o `=` do servidor
    const texto = textoDe(i);
    return palavras.every((p) => texto.includes(p));
  };
  // CAMPO-01: o mesmo saldo vendável do servidor: lote vencido de produto que bloqueia vencido não conta
  const hoje = hojeISO();
  const vendavel = (i: Item) => saldoVendavel(i, hoje);
  const semSaldoOK = (i: Item) => i.sem_saldo_ok ?? i.tipo === "servico";
  const comSaldo = (i: Item) => !c.com_estoque || vendavel(i) > 0;
  // «para o cliente» segue a regra do vendedor mesmo para quem tem a visão completa (o aparelho dele guarda o catálogo inteiro): o que tem saldo
  // na loja e o que o servidor mantém sem saldo (`sem_saldo_ok`: serviço, item que não movimenta estoque, grupo liberado «sem estoque»; a
  // mesma condição do `vis` de vendas/campo.go). Cache de antes do campo existir: só o serviço, como era (a próxima sincronia completa o traz).
  // O que o vendedor só tem pelo alternativo também não vai ao cliente. Com o interruptor de estoque da empresa desligado (`filtrar_estoque`),
  // o servidor devolve tudo, com saldo ou sem, até em «para o cliente» (vendas/campo.go): o aparelho mostra o mesmo (UX-58).
  const filtrarEstoque = base.filtrar_estoque !== false;
  const paraCliente = !!c.para_cliente && base.visao_completa && filtrarEstoque;
  const paraClienteOK = (i: Item) => !paraCliente || semSaldoOK(i) || vendavel(i) > 0;
  // Quem já é vendedor tem o cache filtrado pelo servidor, que só manda linha sem saldo (fora as `sem_saldo_ok`) por causa de um alternativo com
  // saldo. A linha com alternativo cadastrado fica só enquanto ele tiver saldo no aparelho (o chip «Alternativas com saldo» precisa dela) e
  // nunca vai para o cliente: sai quando o alternativo é desativado sem nada mudar no item.
  const temAlternativa = (i: Item) => [i.id, ...(i.variacoes ?? []).map((v) => v.item_id)].some((id) => alternativasDoAparelho(todos, id, 1, hoje, base.loja_id).alternativas.length > 0);
  const declaraPar = (i: Item) => !!i.alternativas?.length || (i.variacoes ?? []).some((v) => v.alternativas?.length);
  const doVendedor = (i: Item) => {
    if (base.visao_completa || !filtrarEstoque || semSaldoOK(i) || vendavel(i) > 0) return true;
    if (declaraPar(i)) return !c.para_cliente && temAlternativa(i);
    return Number(i.estoque) <= 0; // sem alternativo cadastrado: sai só o lote que venceu
  };
  const so = c.ids ? new Set(c.ids.split(",")) : null; // só estes produtos: repetir pedido e «Pôr N», como o `ids` do servidor
  const buscados = emOrdem(todos).filter((i) => (!so || so.has(i.id)) && casa(i) && comSaldo(i) && paraClienteOK(i) && doVendedor(i));

  const porGrupo = new Map<string, { id: string | null; nome: string; quantidade: number }>();
  for (const i of buscados) {
    const k = i.grupo_id ?? "sem";
    const g = porGrupo.get(k) ?? { id: i.grupo_id, nome: i.grupo_nome || SEM_GRUPO, quantidade: 0 };
    g.quantidade++;
    porGrupo.set(k, g);
  }
  // como no servidor: grupos com nome em ordem alfabética, «sem grupo» por último
  const grupos = [...porGrupo.values()].sort((a, b) => Number(a.id === null) - Number(b.id === null) || ordemNome(a.nome, b.nome));

  const doGrupo = c.grupo_id ? buscados.filter((i) => (c.grupo_id === "sem" ? i.grupo_id === null : i.grupo_id === c.grupo_id)) : buscados;
  const ordenados = doGrupo; // já em ordem de nome (a lista inteira foi ordenada uma vez)
  const per = c.per_page ?? 100;
  const page = c.page ?? 1;
  return {
    items: ordenados.slice((page - 1) * per, page * per),
    total: ordenados.length,
    page,
    per_page: per,
    loja_id: base.loja_id,
    visao_completa: base.visao_completa && !c.para_cliente && !c.como_vendedor,
    filtrar_estoque: filtrarEstoque,
    grupos: grupos as Schemas["CampoGrupo"][], // o id do «sem grupo» é nulo (o tipo gerado não admite)
    removidos: [],
    sincronizado_em: base.sincronizado_em,
    versao: 0,
    reiniciar: false,
    ate: "",
    proximo: "",
  };
}
