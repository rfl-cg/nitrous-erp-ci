// Levar ao pedido o que já se sabe do cliente: «Repetir» uma compra (VU-21), «Pôr N» (VU-18) e a sugestão de pedido usam a mesma leitura do
// catálogo e o mesmo `adicionar` do carrinho, então preço, tabela, promoção, saldo e teto de desconto são sempre os de hoje. O pedido
// aberto de outro cliente nunca é perdido: vai para os Rascunhos, como o «Continuar» de um rascunho já faz. Nada é enviado sozinho.
import type { Schemas } from "@nitrous/api-client";
import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { hojeISO } from "../../lib/datas";
import { msgErroSimples } from "../../lib/erro";
import { escopoDe, type Escopo } from "../../lib/offline/armazem";
import { ehErroDeRede } from "../../lib/offline/rede";
import { numeroAte } from "../../lib/numeros";
import { useMe } from "../../lib/session";
import { useToast } from "../../ui/ui";
import { consultarCatalogo } from "./catalogo-local";
import { rascunhoAgora, useCarrinho } from "./carrinho";
import { guardar } from "./guardados";
import { useRegrasCampo } from "./regras";
import { planejarRepeticao, type LinhaCompra, type Pedir } from "./repetir-regras";

/** Os produtos do catálogo de hoje (servidor; sem sinal, o que o aparelho baixou), só os pedidos. */
export async function itensDoCatalogo(escopo: Escopo, paiIds: string[]): Promise<Schemas["CampoItem"][]> {
  const unicos = [...new Set(paiIds)];
  if (!unicos.length) return [];
  return (await consultarCatalogo(escopo, { ids: unicos.join(","), per_page: 500 })).items;
}

export type Compra = Schemas["Compra360"];
export type NaoLevou = Schemas["ItemNaoLevou"];

/** «Pôr N»: a linha de «Costuma levar e não levou» como uma linha a repetir, sem preço antigo para comparar. */
const linhaDoQueFaltou = (i: NaoLevou): LinhaCompra => ({
  item_id: i.item_id, pai_id: i.pai_id ?? i.item_id, nome: i.nome, variacao: "", quantidade: i.quantidade ?? String(Math.round(Number(i.qtd_media)) || 1),
  valor_anterior: "", tabela_id: null, tabela_nome: "", fora: "", motivo: "", embalagem: "", embalagem_id: null, kit: false, kit_por_componentes: !!i.kit_por_componentes, sem_estoque: false, com_desconto: false,
});

const SEM_CATALOGO = "Sem conexão e este aparelho não tem o catálogo. O pedido não foi alterado: selecione no catálogo após a reconexão.";
const PEDIDO_MUDOU = "O pedido foi alterado durante a busca dos preços. Nada foi modificado: toque novamente.";

/** Uma ação de cada vez no aplicativo inteiro: fechar e reabrir a ficha com o catálogo ainda respondendo não soma duas vezes. */
let emCurso = false;

/**
 * O pedido em andamento de outro cliente, com itens, vai para os Rascunhos antes da troca de cliente. Devolve o nome do dono dele
 * (ou nada, se não havia o que guardar), e `null` se o pedido mudou enquanto era guardado: aí nada é trocado.
 */
export async function guardarPedidoDeOutroCliente(c: ReturnType<typeof useCarrinho>, clienteId: string, mudou: () => boolean = () => false): Promise<string | undefined | null> {
  if (!c.cliente || c.cliente.id === clienteId || !c.itens || !c.rascunho) return undefined;
  await guardar(c.rascunho, undefined, true); // se o aparelho não grava, lança e nada é trocado
  if (mudou()) return null;
  c.descartar();
  return c.cliente.nome;
}

export function useLevarAoPedido() {
  const c = useCarrinho();
  const me = useMe().data;
  const nav = useNavigate();
  const toast = useToast();
  const { promos } = useRegrasCampo();
  const [ocupado, setOcupado] = useState(false);

  /**
   * `mudou` diz se o pedido (cliente ou itens) foi mexido desde o toque: a ficha pode ser fechada e o pedido usado enquanto o catálogo
   * responde, e aí nada é trocado.
   */
  const umaVez = async (f: (escopo: Escopo, mudou: () => boolean) => Promise<void>) => {
    if (emCurso) return toast("A busca dos preços ainda está em andamento.");
    if (!me || !c.carregado) return;
    emCurso = true;
    setOcupado(true);
    const noToque = rascunhoAgora();
    const mudou = () => {
      if (rascunhoAgora() === noToque) return false;
      toast(PEDIDO_MUDOU, "erro");
      return true;
    };
    try {
      await f(escopoDe(me), mudou);
    } catch (e) {
      toast(ehErroDeRede(e) ? SEM_CATALOGO : msgErroSimples(e, "Não foi possível incluir no pedido."), "erro");
    } finally {
      emCurso = false;
      setOcupado(false);
    }
  };

  const mesmoCliente = (id: string) => !c.cliente || c.cliente.id === id;
  const noPedido = (id: string) => (item_id: string) => (mesmoCliente(id) ? c.linhas.filter((l) => l.item_id === item_id).reduce((t, l) => t + (Number(l.quantidade) || 0), 0) : 0);
  const hojeDe = (id: string) => ({ regras: promos, precoNoPedido: (item_id: string) => (mesmoCliente(id) ? c.linhas.find((l) => l.item_id === item_id)?.valor_unit : undefined) });

  /**
   * Deixa o pedido em andamento com este cliente; o de outro cliente, com itens, vai antes para os Rascunhos. Devolve o nome do dono dele,
   * ou `null` se o pedido mudou enquanto era guardado (e nada é trocado).
   */
  const preparar = async (cliente: { id: string; nome: string }, mudou: () => boolean): Promise<{ guardado_de?: string } | null> => {
    const guardado_de = await guardarPedidoDeOutroCliente(c, cliente.id, mudou);
    if (guardado_de === null) return null;
    if (guardado_de || c.cliente?.id !== cliente.id) c.definirCliente(cliente);
    return { guardado_de };
  };

  const levar = (entrar: Pedir[]) => {
    let somou = false;
    for (const p of entrar) somou = c.adicionar(p.item, { variacao: p.variacao, tabela_id: p.tabela_id, quantidade: p.quantidade, valor_unit: p.valor_unit }).somou || somou;
    return somou;
  };

  /** Repete uma compra: monta o pedido e abre a tela dele, com o que mudou. */
  const repetir = (cliente: { id: string; nome: string }, compra: Compra) => umaVez(async (escopo, mudou) => {
    const linhas = compra.linhas ?? [];
    const catalogo = await itensDoCatalogo(escopo, linhas.map((l) => l.pai_id));
    if (mudou()) return;
    const plano = planejarRepeticao(linhas, catalogo, noPedido(cliente.id), hojeISO(), hojeDe(cliente.id));
    // nada entraria: o pedido aberto de outro cliente fica onde está, e o motivo é dito aqui mesmo
    if (!plano.entrar.length && !mesmoCliente(cliente.id) && c.itens > 0) {
      toast(`Nada daquela compra pode ser vendido hoje: ${plano.notas.filter((n) => n.tipo === "fora").map((n) => `${n.nome} (${n.texto})`).join(", ")}. O pedido de ${c.cliente!.nome} continua aberto.`, "erro");
      return;
    }
    const tinha = mesmoCliente(cliente.id) && c.itens > 0;
    const pronto = await preparar(cliente, mudou);
    if (!pronto) return;
    const { guardado_de } = pronto;
    levar(plano.entrar);
    c.definirRepeticao({ data: compra.data, numero: compra.numero, incluidos: plano.entrar.length, notas: plano.notas, somou: tinha && plano.entrar.length > 0, guardado_de });
    void nav({ to: "/campo/pedido" });
  });

  /** «Pôr N»: soma um item e fica na ficha. */
  const por = (cliente: { id: string; nome: string }, item: NaoLevou) => umaVez(async (escopo, mudou) => {
    const linha = linhaDoQueFaltou(item);
    const catalogo = await itensDoCatalogo(escopo, [linha.pai_id]);
    if (mudou()) return;
    const plano = planejarRepeticao([linha], catalogo, noPedido(cliente.id), hojeISO(), hojeDe(cliente.id));
    const p = plano.entrar[0];
    if (!p) {
      toast(`${item.nome}: ${plano.notas[0]?.texto ?? "não é possível incluir no pedido"}.`, "erro");
      return;
    }
    const pronto = await preparar(cliente, mudou);
    if (!pronto) return;
    const { guardado_de } = pronto;
    const somou = levar([p]);
    const aviso = plano.notas.find((n) => n.tipo === "estoque");
    toast([
      somou && !guardado_de ? `Quantidade somada ao pedido: ${numeroAte(p.quantidade, 3)} de ${p.nome}.` : `Incluído no pedido: ${numeroAte(p.quantidade, 3)} de ${p.nome}.`,
      guardado_de ? `O pedido de ${guardado_de} foi salvo em Rascunhos.` : "",
      aviso ? `Atenção: ${aviso.texto}.` : "",
    ].filter(Boolean).join(" "));
  });

  /** «Vender» (CEL-04): o pedido em andamento passa a ser deste cliente e o catálogo abre. */
  const vender = (cliente: { id: string; nome: string }) => umaVez(async (_escopo, mudou) => {
    const pronto = await preparar(cliente, mudou);
    if (!pronto) return;
    if (pronto.guardado_de) toast(`O pedido de ${pronto.guardado_de} foi salvo em Rascunhos.`);
    void nav({ to: "/campo" });
  });

  return { carrinho: c, ocupado: ocupado || !c.carregado, repetir, por, vender };
}
