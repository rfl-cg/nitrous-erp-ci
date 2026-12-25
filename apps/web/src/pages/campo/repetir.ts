// Levar ao pedido o que já se sabe do cliente: «Repetir» uma compra (VU-21), «Pôr N» (VU-18) e a sugestão de pedido usam a mesma leitura do
// catálogo e o mesmo `adicionar` do carrinho, então preço, tabela, promoção, saldo e teto de desconto são sempre os de hoje. O pedido
// aberto de outro cliente nunca é perdido: vai para os Rascunhos, como o «Continuar» de um rascunho já faz. Nada é enviado sozinho.
import type { Schemas } from "@nitrous/api-client";
import { useNavigate } from "@tanstack/react-router";
import { useRef, useState } from "react";
import { hojeISO } from "../../lib/datas";
import { msgErroSimples } from "../../lib/erro";
import { escopoDe, type Escopo } from "../../lib/offline/armazem";
import { ehErroDeRede } from "../../lib/offline/rede";
import { numeroAte } from "../../lib/numeros";
import { useMe } from "../../lib/session";
import { useToast } from "../../ui/ui";
import { consultarCatalogo } from "./catalogo-local";
import { useCarrinho } from "./carrinho";
import { guardar } from "./guardados";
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
  valor_anterior: "", tabela_id: null, tabela_nome: "", fora: "", kit: false, sem_estoque: false, com_desconto: false,
});

const SEM_CATALOGO = "Sem sinal e este aparelho não tem o catálogo. Seu pedido ficou como estava: escolha no catálogo quando voltar.";

export function useLevarAoPedido() {
  const c = useCarrinho();
  const me = useMe().data;
  const nav = useNavigate();
  const toast = useToast();
  const [ocupado, setOcupado] = useState(false);
  const emCurso = useRef(false);

  /** Uma ação de cada vez: o toque repetido enquanto o catálogo responde não soma duas vezes. */
  const umaVez = async (f: (escopo: Escopo) => Promise<void>) => {
    if (emCurso.current || !me || !c.carregado) return;
    emCurso.current = true;
    setOcupado(true);
    try {
      await f(escopoDe(me));
    } catch (e) {
      toast(ehErroDeRede(e) ? SEM_CATALOGO : msgErroSimples(e, "Não foi possível pôr no pedido."), "erro");
    } finally {
      emCurso.current = false;
      setOcupado(false);
    }
  };

  const mesmoCliente = (id: string) => !c.cliente || c.cliente.id === id;
  const noPedido = (id: string) => (item_id: string) => (mesmoCliente(id) ? c.linhas.filter((l) => l.item_id === item_id).reduce((t, l) => t + (Number(l.quantidade) || 0), 0) : 0);

  /** Deixa o pedido em andamento com este cliente; o de outro cliente, com itens, vai antes para os Rascunhos. Devolve o nome do dono dele. */
  const preparar = async (cliente: { id: string; nome: string }): Promise<string | undefined> => {
    let guardadoDe: string | undefined;
    if (!mesmoCliente(cliente.id) && c.itens > 0 && c.rascunho) {
      await guardar(c.rascunho, undefined, true); // se o aparelho não grava, lança e nada é trocado
      guardadoDe = c.cliente!.nome;
      c.descartar();
    }
    if (guardadoDe || c.cliente?.id !== cliente.id) c.definirCliente(cliente);
    return guardadoDe;
  };

  const levar = (entrar: Pedir[]) => {
    let somou = false;
    for (const p of entrar) somou = c.adicionar(p.item, { variacao: p.variacao, tabela_id: p.tabela_id, quantidade: p.quantidade }).somou || somou;
    return somou;
  };

  /** Repete uma compra: monta o pedido e abre a tela dele, com o que mudou. */
  const repetir = (cliente: { id: string; nome: string }, compra: Compra) => umaVez(async (escopo) => {
    const linhas = compra.linhas ?? [];
    const catalogo = await itensDoCatalogo(escopo, linhas.map((l) => l.pai_id));
    const plano = planejarRepeticao(linhas, catalogo, noPedido(cliente.id), hojeISO());
    // nada entraria: o pedido aberto de outro cliente fica onde está, e o motivo é dito aqui mesmo
    if (!plano.entrar.length && !mesmoCliente(cliente.id) && c.itens > 0) {
      toast(`Nada daquela compra pode ser vendido hoje: ${plano.notas.filter((n) => n.tipo === "fora").map((n) => `${n.nome} (${n.texto})`).join(", ")}. O pedido de ${c.cliente!.nome} continua aberto.`, "erro");
      return;
    }
    const tinha = mesmoCliente(cliente.id) && c.itens > 0;
    const guardado_de = await preparar(cliente);
    levar(plano.entrar);
    c.definirRepeticao({ data: compra.data, numero: compra.numero, incluidos: plano.entrar.length, notas: plano.notas, somou: tinha && plano.entrar.length > 0, guardado_de });
    void nav({ to: "/campo/pedido" });
  });

  /** «Pôr N»: soma um item e fica na ficha. */
  const por = (cliente: { id: string; nome: string }, item: NaoLevou) => umaVez(async (escopo) => {
    const linha = linhaDoQueFaltou(item);
    const catalogo = await itensDoCatalogo(escopo, [linha.pai_id]);
    const plano = planejarRepeticao([linha], catalogo, noPedido(cliente.id), hojeISO());
    const p = plano.entrar[0];
    if (!p) {
      toast(`${item.nome}: ${plano.notas[0]?.texto ?? "não dá para pôr no pedido"}.`, "erro");
      return;
    }
    const guardado_de = await preparar(cliente);
    const somou = levar([p]);
    const aviso = plano.notas.find((n) => n.tipo === "estoque");
    toast([
      somou && !guardado_de ? `Somei ${numeroAte(p.quantidade, 3)} de ${p.nome} ao que já estava no pedido.` : `Pus ${numeroAte(p.quantidade, 3)} de ${p.nome} no pedido.`,
      guardado_de ? `O pedido de ${guardado_de} ficou guardado em Rascunhos.` : "",
      aviso ? `Atenção: ${aviso.texto}.` : "",
    ].filter(Boolean).join(" "));
  });

  return { carrinho: c, ocupado: ocupado || !c.carregado, repetir, por };
}
