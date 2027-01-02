// Fila de envio do Modo vendedor (LX-00a): o que o vendedor fez sem sinal e ainda precisa subir, em ordem, uma vez só cada.
// Esqueleto: a fila, a chave de idempotência e o recuo; mandar pedido de verdade é do VC-06/VC-08 (e cliente novo, do VC-08).
//
// Regras (prévia, §7):
//  - cada item nasce com uma `Idempotency-Key` (UUID) que vai no cabeçalho em toda tentativa: se a resposta se perde e o envio
//    repete, o servidor devolve o mesmo resultado em vez de criar de novo (W-04: o service grava a resposta na transação do documento, por
//    24 h, e a repetição volta com `Idempotent-Replayed: true`). No envio HTTP cru (`envioDaResposta`), um 409 (chamada ainda em processamento)
//    vai para «revisao» como as outras recusas; só `envioFalhou` (fila do campo, por `api.call`) o trata como passageiro.
//  - sobe em ordem e PARA na primeira falha de rede (ou 5xx/429/408, regra única em `envio.ts`): tenta de novo com recuo exponencial (2 s, 4 s, 8 s... até 5 min, ±20%);
//  - o servidor recusou (4xx): o item vai para «revisao» com o motivo e NUNCA é descartado; a fila segue com os próximos.
import { criarAvisos } from "../store-externo";
import { api } from "../session";
import { daLoja, envioDaResposta, ESPERA_SUSPENSAO_MS, marcarSuspensao } from "./envio";
import { sessaoRecusada } from "./sessao-recusada";
import { aparelhoApagado, colecao, exigirGravado, type Escopo } from "./armazem";
import { falhouUmRecurso, marcarOk } from "./rede";
import { novoId } from "../id";

export type EstadoItem = "pendente" | "revisao";
export type ItemFila = {
  id: string;
  seq: number;
  tipo: string;
  metodo: "POST" | "PUT" | "PATCH" | "DELETE";
  /** Caminho da API sem o `/v1` (ex.: `/vendas/pedidos`). */
  caminho: string;
  corpo?: unknown;
  idempotency_key: string;
  criado_em: string;
  tentativas: number;
  /** Só tenta de novo a partir deste instante (ms desde 1970). */
  proxima_em: number;
  estado: EstadoItem;
  erro?: string;
  /** O que o enviador quis guardar sobre a recusa (ex.: o cadastro existente de um cliente duplicado, VC-08). */
  dados?: unknown;
  /** TROCA-LOJA-63: a loja em que o item foi feito (a do escopo da fila), preenchida na hora do envio. */
  loja_id?: string;
};
export type NovoItem = Pick<ItemFila, "tipo" | "metodo" | "caminho" | "corpo"> & { idempotency_key?: string };

/**
 * Resultado de uma tentativa. `recusado`: o enviador já tratou a recusa (o item não é mais necessário). `espera`: o item ainda não pode subir
 * (depende de outro, ex.: pedido de cliente novo que ainda não existe no sistema); fica como está e a fila segue com os próximos.
 */
export type Envio =
  /** `largado`: a pessoa descartou ou tirou da fila antes do envio: nada foi mandado e não conta como enviado. */
  | { ok: true; recusado?: boolean; largado?: boolean }
  | { ok: false; rede: true }
  | { ok: false; espera: true }
  /** SEG-77: o sistema suspendeu os envios (ver `envio.ts`): a rodada para, o item fica como está, sem gastar tentativa. */
  | { ok: false; suspenso: true }
  /** `codigo`: a regra de negócio que recusou (o fim do `type` do problema), quando a API diz qual foi. */
  | { ok: false; rede: false; status: number; mensagem: string; dados?: unknown; codigo?: string };
export type Enviador = (item: ItemFila) => Promise<Envio>;

export const ATRASO_BASE_MS = 2_000;
export const ATRASO_MAX_MS = 300_000;

/** Espera antes da tentativa seguinte, depois de `tentativas` falhas: 2 s · 2^(n-1), teto de 5 min, com ±20% para não sincronizar vários aparelhos. */
export function atrasoDaTentativa(tentativas: number, aleatorio: () => number = Math.random): number {
  const base = Math.min(ATRASO_MAX_MS, ATRASO_BASE_MS * 2 ** Math.max(0, tentativas - 1));
  return Math.round(base * (0.8 + 0.4 * aleatorio()));
}

let ultimoSeq = 0;
const proximoSeq = () => (ultimoSeq = Math.max(Date.now(), ultimoSeq + 1));

/** Envio de verdade: o mesmo cliente da API (renova o token sozinho), com a chave de idempotência no cabeçalho. */
export const enviarHttp: Enviador = async (item) => {
  try {
    const res = await api.fetch(
      new Request(`/v1${item.caminho}`, {
        method: item.metodo,
        credentials: "include",
        headers: { "Content-Type": "application/json", "Idempotency-Key": item.idempotency_key, ...daLoja(item.loja_id) },
        body: item.corpo === undefined ? undefined : JSON.stringify(item.corpo),
      }),
    );
    return await envioDaResposta(res);
  } catch {
    return { ok: false, rede: true };
  }
};

type Pedido = { enviar: Enviador; agora: () => number };
/**
 * O guardado ainda é o que foi lido para mandar? Quem corrige um item troca a chave de idempotência; quem descarta o apaga. É a trava da
 * rodada (antes de gravar a resposta) e a do pedido, que só sai depois de outras esperas (`aindaNaFila`).
 */
const oMesmoEnvio = (lido: ItemFila, atual: ItemFila | undefined) => atual?.idempotency_key === lido.idempotency_key;
/** A rodada em curso de cada dono; `outra` guarda quem chamou enquanto ela subia (item novo não pode esperar os 5 min do motor). */
const emAndamento = new Map<string, { fim?: Promise<ResultadoFila>; outra?: Pedido }>();

// Quem precisa saber da fila (a faixa de aviso, o contador da aba, a folha de sincronização) escuta aqui. `aoEnfileirar` só toca quando entra item novo:
// o motor usa para tentar subir logo, sem reagir às gravações que a própria rodada faz.
const avisosFila = criarAvisos();
const avisosNovos = criarAvisos();
const avisar = avisosFila.avisar;
export const aoMudarFila = avisosFila.assinar;
export const aoEnfileirar = avisosNovos.assinar;
export type ResultadoFila = { enviados: number; parou: "rede" | "espera" | "suspenso" | null; revisao: number };

/** O que a mensagem de «não consegui guardar» chama cada tipo de item (ROB-90). */
const GUARDA_O: Record<string, string> = { pedido: "o pedido", cliente: "o cadastro do cliente", visita: "a visita", contagem: "a leitura", prospeccao: "a prospecção", entrega: "a entrega", agenda: "a conclusão", visita_ditada: "o relato da visita" };

export function filaCampo(e: Escopo) {
  const c = colecao<ItemFila>("fila", e);
  const ordenada = async () => (await c.listar()).sort((a, b) => a.seq - b.seq || a.id.localeCompare(b.id));
  return {
    async enfileirar(n: NovoItem): Promise<ItemFila> {
      const item: ItemFila = { id: novoId(), seq: proximoSeq(), tipo: n.tipo, metodo: n.metodo, caminho: n.caminho, corpo: n.corpo, idempotency_key: n.idempotency_key ?? novoId(), criado_em: new Date().toISOString(), tentativas: 0, proxima_em: 0, estado: "pendente" };
      // ROB-90: se o aparelho não guardou (sem IndexedDB, cota cheia), o item NÃO existe: lança, sem avisar ninguém e sem dizer «Na fila»
      exigirGravado(await c.gravar(item.id, item), GUARDA_O[n.tipo] ?? "o envio");
      avisar();
      avisosNovos.avisar();
      return item;
    },
    /** Muda campos de um item que ainda está na fila (ex.: «criar mesmo assim» no cliente duplicado). */
    async atualizar(id: string, patch: Partial<Pick<ItemFila, "corpo" | "estado" | "erro" | "dados" | "proxima_em" | "idempotency_key">>): Promise<boolean> {
      let havia = false;
      const gravou = await c.mudar(id, (i) => (i ? ((havia = true), { ...i, ...patch }) : undefined));
      avisar();
      return gravou && havia; // quem promete «guardado» confere (`exigirGravado`)
    },
    /** «Descartar» que mexe em mais de um item: tudo numa transação só. `false`: o aparelho não gravou e nada mudou. */
    async transformar(f: (itens: ItemFila[]) => { grava?: ItemFila[]; apaga?: string[] }): Promise<boolean> {
      const gravou = await c.mudarTodos((itens) => {
        const m = f(itens);
        return { grava: m.grava?.map((i) => [i.id, i]), remove: m.apaga };
      });
      avisar();
      return gravou;
    },
    listar: ordenada,
    /** O item ainda está na fila, sem ter sido descartado nem corrigido? Pergunte logo antes de mandar o que demorou a preparar. */
    aindaNaFila: async (item: ItemFila): Promise<boolean> => oMesmoEnvio(item, await c.ler(item.id)),
    async pendentes(): Promise<number> {
      return (await c.listar()).filter((i) => i.estado === "pendente").length;
    },
    /** «Precisa de revisão» → volta para a fila (o vendedor corrigiu ou quer insistir). */
    async reenviar(id: string): Promise<void> {
      await c.mudar(id, (i) => (i ? { ...i, estado: "pendente", erro: undefined, dados: undefined, proxima_em: 0 } : undefined));
      avisar();
    },
    async descartar(id: string): Promise<void> {
      await c.apagar(id);
      avisar();
    },
    /** Quando a fila volta a ter o que tentar (ms), ou null se nada espera. Serve para agendar a próxima rodada. */
    async proximaTentativa(): Promise<number | null> {
      const p = (await ordenada()).find((i) => i.estado === "pendente");
      return p ? p.proxima_em : null;
    },
    /**
     * Uma rodada: sobe em ordem até esvaziar ou falhar. Chamadas simultâneas do mesmo dono dividem a mesma rodada; o que entrou na fila
     * depois que ela começou sobe numa passada seguinte, com o enviador de quem chamou por último. Por isso o enviador é obrigatório e tem de
     * saber subir todos os tipos da fila (no campo, `enviadorCampo`): um que só sabe um tipo mandaria os outros crus e eles seriam recusados.
     * A pessoa (ou outra aba) pode descartar ou corrigir um item com a rodada em curso: cada um é relido na hora de mandar, e a resposta
     * só mexe no item se ele ainda é o que foi mandado. O descartado não volta e o corrigido não perde a correção.
     */
    processar(enviar: Enviador, agora: () => number = Date.now): Promise<ResultadoFila> {
      const dono = `${e.user_id}:${e.loja_id}`;
      const rodando = emAndamento.get(dono);
      if (rodando) {
        rodando.outra = { enviar, agora };
        return rodando.fim!;
      }
      const vez: { fim?: Promise<ResultadoFila>; outra?: Pedido } = {};
      const r: ResultadoFila = { enviados: 0, parou: null, revisao: 0 };
      const passada = async ({ enviar, agora }: Pedido): Promise<void> => {
        for (const { id } of await ordenada()) {
          const item = await c.ler(id); // relido antes das travas abaixo: entre elas e o envio não há espera
          // a pessoa saiu e o aparelho foi apagado: o motor para antes de mandar mais alguma coisa (o item em voo já foi e não grava mais nada)
          if (aparelhoApagado()) break;
          // SESSAO-CAMPO-2: o servidor encerrou a sessão: nada sai até a pessoa entrar de novo
          if (sessaoRecusada()) break;
          if (!item || item.estado !== "pendente") continue;
          if (item.proxima_em > agora()) {
            r.parou = "espera";
            return;
          }
          const envio = await enviar({ ...item, loja_id: e.loja_id });
          if (!envio.ok && sessaoRecusada()) break; // a recusa é da sessão, não do item: ele fica como estava
          // a chave muda quando o corpo muda: com outra chave (ou sem o item) esta resposta já não é sobre o que está guardado
          const seForOMesmo = (f: (atual: ItemFila) => ItemFila | null) => c.mudar(item.id, (atual) => (oMesmoEnvio(item, atual) ? f(atual!) : undefined));
          if (envio.ok) {
            marcarOk();
            marcarSuspensao(false);
            await seForOMesmo(() => null);
            if (envio.recusado) r.revisao++;
            else if (!envio.largado) r.enviados++;
          } else if ("espera" in envio) {
            continue;
          } else if ("suspenso" in envio) {
            marcarOk(); // o sistema respondeu
            await seForOMesmo((atual) => ({ ...atual, proxima_em: agora() + ESPERA_SUSPENSAO_MS }));
            r.parou = "suspenso";
            return;
          } else if (envio.rede) {
            const tentativas = item.tentativas + 1;
            await seForOMesmo((atual) => ({ ...atual, tentativas, proxima_em: agora() + atrasoDaTentativa(tentativas) }));
            void falhouUmRecurso();
            r.parou = "rede";
            return;
          } else {
            marcarOk();
            marcarSuspensao(false);
            await seForOMesmo((atual) => ({ ...atual, tentativas: item.tentativas + 1, estado: "revisao", erro: envio.mensagem, dados: envio.dados }));
            r.revisao++;
          }
        }
      };
      vez.fim = (async () => {
        for (let pedido: Pedido | undefined = { enviar, agora }; pedido && !r.parou; pedido = vez.outra) {
          vez.outra = undefined;
          await passada(pedido);
        }
        return r;
      })().finally(() => {
        emAndamento.delete(dono);
        avisar();
      });
      emAndamento.set(dono, vez);
      return vez.fim;
    },
  };
}
