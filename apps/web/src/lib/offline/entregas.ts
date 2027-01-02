// Entregas sem sinal (LX-07), em cima da fila do LX-00a (`lib/offline/fila`) e do armazém `meta`.
// O aparelho guarda as cargas do entregador (a lista inteira, com paradas e separação). Cada ação da rua muda a cópia local na hora e entra
// na fila como um envio idempotente (`Idempotency-Key` + a própria regra do servidor: repetir «entregar» devolve o que já foi feito, sem
// baixar duas vezes nem repetir as automações da situação). A fila sobe em ordem; quando a carga não tem mais nada pendente, a resposta
// do servidor substitui a cópia local.
import { meta, type Escopo } from "./armazem";
import { envioDaResposta, daLoja } from "./envio";
import { filaCampo, type Envio, type ItemFila } from "./fila";
import { criarAvisos } from "../store-externo";
import { api } from "../session";
import { ehStatus } from "../erro";
import { aplicarLocal, cargaAberta, corpoDe, type Acao, type Carga } from "./entregas-regras";
import { comTrava } from "../trava";

export { aplicarLocal, cargaAberta, paradaAberta, proximoSeparado, RECEBEU_NOME_MAX, resumoSeparacao, textoBipe, valorRecebidoValido } from "./entregas-regras";
export type { Acao, Carga, ItemSeparacao, Parada, Ponto } from "./entregas-regras";

export const TIPO_ENTREGA = "entrega";

const armazem = (e: Escopo) => meta<Carga[]>("entregas-cargas", e);

const avisos = criarAvisos();
const avisar = avisos.avisar;
/** Quem mostra cargas escuta aqui (a cópia local mudou). */
export const aoMudarCargas = avisos.assinar;

export const cargasLocais = async (e: Escopo): Promise<Carga[]> => (await armazem(e).ler()) ?? [];
const gravarCargas = async (e: Escopo, lista: Carga[]) => {
  await armazem(e).gravar(lista);
  avisar();
};
/** Quem lê a cópia local para regravá-la faz tudo aqui dentro, um por vez: a resposta do servidor que chega no meio não passa por cima
 *  do que a pessoa acabou de registrar (nem o contrário). Não chame a rede aqui dentro. */
const comCopia = <T>(e: Escopo, acao: () => Promise<T>) => comTrava(`nitrous-entregas:${e.user_id}:${e.loja_id}`, acao, true);

const idDaCarga = (item: ItemFila) => /^\/entregas\/([0-9a-f-]{36})\//.exec(item.caminho)?.[1];
/** Cargas que ainda têm envio esperando na fila (a cópia local manda sobre o servidor). */
async function comPendencia(e: Escopo): Promise<Set<string>> {
  const ids = new Set<string>();
  for (const i of await filaCampo(e).listar()) if (i.tipo === TIPO_ENTREGA) {
    const id = idDaCarga(i);
    if (id) ids.add(id);
  }
  return ids;
}

/** Baixa as cargas abertas do entregador para o aparelho (com sinal). Não mexe nas cargas que ainda têm envio pendente. */
export async function sincronizarEntregas(e: Escopo): Promise<void> {
  const inicio = await cargasLocais(e);
  const antes = new Map(inicio.map((c) => [c.id, JSON.stringify(c)]));
  const jaPendentes = await comPendencia(e);
  const pag = await api.call(api.client.GET("/entregas", { params: { query: { minhas: true, ativas: true, per_page: 50 } } }));
  const baixar = (id: string) => api.call(api.client.GET("/entregas/{id}", { params: { path: { id } } }));
  const baixadas = new Map<string, Carga>();
  for (const r of pag.items) if (!jaPendentes.has(r.id)) baixadas.set(r.id, await baixar(r.id));
  // A carga montada aqui para outro entregador nunca vem em «minhas»: enquanto está aberta, fica no aparelho (quem montou faz a separação).
  for (const l of inicio) {
    if (!l.montada_aqui || jaPendentes.has(l.id) || pag.items.some((r) => r.id === l.id)) continue;
    const atual = await baixar(l.id).catch((err: unknown) => {
      if (ehStatus(err, 403, 404)) return null;
      throw err;
    });
    if (atual && cargaAberta(atual)) baixadas.set(l.id, { ...atual, montada_aqui: true });
  }
  await comCopia(e, async () => {
    const locais = await cargasLocais(e);
    const pendentes = await comPendencia(e);
    // o aparelho manda quando há envio esperando ou a cópia mudou enquanto baixava (ação registrada, resposta de envio, carga montada)
    const doAparelho = new Map(locais.filter((l) => pendentes.has(l.id) || jaPendentes.has(l.id) || antes.get(l.id) !== JSON.stringify(l)).map((l) => [l.id, l]));
    // o que o servidor não lista mais (concluído, cancelado) sai, a menos que o aparelho ainda mande nele
    const ids = new Set([...pag.items.map((r) => r.id), ...locais.map((l) => l.id)]);
    await gravarCargas(e, [...ids].flatMap((id) => doAparelho.get(id) ?? baixadas.get(id) ?? []));
  });
}

/** Guarda no aparelho uma carga que o servidor acabou de devolver (montagem ou leitura). */
export const guardarCarga = (e: Escopo, c: Carga) => comCopia(e, () => porNaCopia(e, c));

async function porNaCopia(e: Escopo, c: Carga) {
  const lista = await cargasLocais(e);
  const montada_aqui = c.montada_aqui || lista.find((x) => x.id === c.id)?.montada_aqui; // a resposta do servidor não traz a marca
  await gravarCargas(e, [{ ...c, montada_aqui }, ...lista.filter((x) => x.id !== c.id)]);
}

/**
 * Registra uma ação da rua: muda a cópia do aparelho e põe o envio na fila (sobe agora, se houver sinal, ou quando o sinal voltar).
 * Devolve a carga como ficou localmente.
 */
export function registrar(e: Escopo, cargaId: string, a: Acao): Promise<Carga | undefined> {
  return comCopia(e, async () => {
    const lista = await cargasLocais(e);
    const atual = lista.find((c) => c.id === cargaId);
    if (!atual) return undefined;
    const nova = aplicarLocal(atual, a);
    await gravarCargas(e, lista.map((c) => (c.id === cargaId ? nova : c)));
    const r = corpoDe(a);
    try {
      await filaCampo(e).enfileirar({ tipo: TIPO_ENTREGA, metodo: r.metodo, caminho: `/entregas/${cargaId}${r.sufixo}`, corpo: r.corpo });
    } catch (x) {
      // ROB-90: o aparelho não guardou o envio: a cópia local volta a ser a de antes (nada de «entregue» que o sistema nunca vai saber)
      await gravarCargas(e, lista);
      throw x;
    }
    return nova;
  });
}

/** O enviador dos itens «entrega»: sobe como está e, se a carga não tem mais nada esperando, troca a cópia local pela resposta do servidor. */
export const enviarEntrega =
  (e: Escopo) =>
  async (item: ItemFila): Promise<Envio> => {
    try {
      const res = await api.fetch(
        new Request(`/v1${item.caminho}`, {
          method: item.metodo,
          credentials: "include",
          headers: { "Content-Type": "application/json", "Idempotency-Key": item.idempotency_key, ...daLoja(e.loja_id) },
          body: item.corpo === undefined ? undefined : JSON.stringify(item.corpo),
        }),
      );
      if (res.ok) {
        // melhor-esforço: o servidor já confirmou (`res.ok`); corpo ilegível só deixa a cópia local como está até a próxima sincronização das cargas
        const carga = (await res.json().catch(() => null)) as Carga | null;
        const id = idDaCarga(item);
        if (carga?.id && id) {
          await comCopia(e, async () => {
            const resto = (await filaCampo(e).listar()).filter((i) => i.id !== item.id && i.tipo === TIPO_ENTREGA && idDaCarga(i) === id);
            if (!resto.length) await porNaCopia(e, carga);
          });
        }
        return { ok: true };
      }
      return await envioDaResposta(res);
    } catch {
      return { ok: false, rede: true };
    }
  };

/** Envios de entrega que o servidor recusou (a pessoa decide: tentar de novo ou descartar). */
export async function entregasEmRevisao(e: Escopo): Promise<ItemFila[]> {
  return (await filaCampo(e).listar()).filter((i) => i.tipo === TIPO_ENTREGA && i.estado === "revisao");
}
