// CRM-G08: «Visita ditada». No check-out o vendedor fala e o servidor devolve o RASCUNHO do formulário (resultado, motivos da lista,
// observação e próxima visita) para ele conferir; nada é gravado até o toque em «Fazer check-out», que segue o caminho de sempre
// (`enfileirarCheckout`). Sem sinal, o áudio fica na MESMA fila do campo (tipo «visita_ditada») e é entendido quando o sinal volta: o
// rascunho espera no aparelho (`meta`), por visita, até o vendedor aplicá-lo ou fechar o check-out (aí o áudio e o rascunho somem).
// A voz usa `reconhecedorServidor` (voz.ts, CO-01) e o servidor, o transcritor da CO-03 e o teto de IA do IA-00.
import type { Schemas } from "@nitrous/api-client";
import { useCallback, useEffect, useRef, useState } from "react";
import { reconhecedorServidor, podeGravarAudio, type Reconhecedor, type Transporte } from "../../lib/voz";
import { msgErroLocal, ehStatus } from "../../lib/erro";
import { meta, type Escopo } from "../../lib/offline/armazem";
import { daLoja, ehLojaMudou, ehSuspensao, envioFalhou } from "../../lib/offline/envio";
import { aoMudarFila, filaCampo, type Envio, type ItemFila } from "../../lib/offline/fila";
import { novoId } from "../../lib/id";
import { api } from "../../lib/session";

export type RascunhoDitado = Schemas["VisitaDitadaOutput"];
/** O servidor aceita até 60 s; para antes, com folga. */
export const DURACAO_MAX_MS = 55_000;
export type CorpoDitadoFila = { visita_id: string; duracao_ms: number; tipo: string; audio: ArrayBuffer; cliente_nome?: string };

const chaveRascunho = (visitaId: string) => `ditado:${visitaId}`;

/** Sobe o áudio e devolve o rascunho. O corpo é o áudio bruto (como `/ia/transcrever`). */
export async function enviarAudioDitado(audio: Blob | ArrayBuffer, tipo: string, ms: number, lojaId?: string): Promise<RascunhoDitado> {
  return (await api.call(api.client.POST("/campo/visita-ditada", { params: { query: { duracao_ms: Math.round(ms) } }, body: audio, bodySerializer: (b: unknown) => b as BodyInit, headers: { "Content-Type": tipo || "audio/webm", ...daLoja(lojaId) } } as never))) as RascunhoDitado;
}

/** O áudio gravado sem sinal entra na fila do campo (guardado como bytes: o IndexedDB não precisa de Blob). */
export async function enfileirarDitado(e: Escopo, d: { visita_id: string; cliente_nome?: string; audio: Blob; duracao_ms: number }): Promise<void> {
  const corpo: CorpoDitadoFila = { visita_id: d.visita_id, duracao_ms: Math.round(d.duracao_ms), tipo: d.audio.type || "audio/webm", audio: await d.audio.arrayBuffer(), cliente_nome: d.cliente_nome };
  await filaCampo(e).enfileirar({ tipo: "visita_ditada", metodo: "POST", caminho: "/campo/visita-ditada", corpo, idempotency_key: novoId() });
}

/**
 * Este endpoint não usa `Idempotency-Key`, então um 409 daqui nunca é «ainda em processamento»: é a transcrição desligada ou o provedor que não
 * entendeu o áudio. Tentar de novo não adianta, e o `envioFalhou` trataria como passageiro e PARARIA a fila inteira (os check-outs e pedidos
 * de trás ficariam esperando por uma fala): vai para revisão.
 */
const recusaFixa = (x: unknown) => ehStatus(x, 409) && !ehLojaMudou(x) && !ehSuspensao(x);

/** O enviador da fila para o tipo «visita_ditada»: guarda o rascunho no aparelho (a tela o mostra) e tira o áudio da fila. Recusa do servidor vai para revisão. */
export async function enviarDitadoDaFila(e: Escopo, item: ItemFila): Promise<Envio> {
  const c = item.corpo as CorpoDitadoFila;
  // o check-out (ou «Descartar») pode ter tirado a fala da fila depois que a rodada começou: não gasta transcrição à toa
  const saiu = async () => !(await filaCampo(e).listar()).some((i) => i.id === item.id);
  if (await saiu()) return { ok: true };
  try {
    const r = await enviarAudioDitado(c.audio, c.tipo, c.duracao_ms, item.loja_id);
    if (await saiu()) return { ok: true }; // descartada durante a transcrição: o resultado não volta para o aparelho
    if (!(await meta<RascunhoDitado>(chaveRascunho(c.visita_id), e).gravar(r))) return { ok: false, rede: false, status: 0, mensagem: "Não foi possível salvar o resultado neste aparelho." };
    return { ok: true };
  } catch (x) {
    // recusa fixa do servidor: vai para revisão em vez de tentar para sempre
    if (recusaFixa(x)) return { ok: false, rede: false, status: 409, mensagem: msgErroLocal(x, "A voz no servidor não está ativada.") };
    return envioFalhou(x);
  }
}

/** O check-out foi feito (ou a pessoa desistiu da fala): o áudio na fila e o rascunho guardado saem do aparelho. */
export async function descartarDitado(e: Escopo, visitaId: string): Promise<void> {
  const f = filaCampo(e);
  for (const i of await f.listar()) if (i.tipo === "visita_ditada" && (i.corpo as CorpoDitadoFila).visita_id === visitaId) await f.descartar(i.id);
  await apagarRascunhoDitado(e, visitaId);
}

/** O que a transcrição de uma fala deixou guardado para a visita. */
export const apagarRascunhoDitado = (e: Escopo, visitaId: string) => meta<RascunhoDitado>(chaveRascunho(visitaId), e).apagar();

/** O que o aparelho guarda desta visita: áudio esperando sinal e/ou rascunho já entendido. */
export function useDitadoGuardado(e: Escopo | undefined, visitaId: string | undefined) {
  const [estado, setEstado] = useState<{ naFila: boolean; recusado: string; pronto: RascunhoDitado | null }>({ naFila: false, recusado: "", pronto: null });
  const dono = e ? `${e.user_id}:${e.loja_id}` : "";
  useEffect(() => {
    if (!e || !visitaId) return setEstado({ naFila: false, recusado: "", pronto: null });
    let vivo = true;
    const ler = async () => {
      const fila = (await filaCampo(e).listar()).filter((i) => i.tipo === "visita_ditada" && (i.corpo as CorpoDitadoFila).visita_id === visitaId);
      const pronto = (await meta<RascunhoDitado>(chaveRascunho(visitaId), e).ler()) ?? null;
      if (vivo) setEstado({ naFila: fila.some((i) => i.estado === "pendente"), recusado: fila.find((i) => i.estado === "revisao")?.erro ?? "", pronto });
    };
    void ler();
    const solta = aoMudarFila(() => void ler());
    return () => {
      vivo = false;
      solta();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- dono resume o escopo; o objeto `e` muda a cada render
  }, [dono, visitaId]);
  const dispensar = useCallback(async () => {
    if (e && visitaId) {
      await descartarDitado(e, visitaId);
      setEstado({ naFila: false, recusado: "", pronto: null });
    }
  }, [e, visitaId]);
  return { ...estado, dispensar };
}

export type EstadoDitado = "parado" | "ouvindo" | "entendendo";

const MSG_ERRO = {
  permissao: "Sem permissão para usar o microfone. Libere nas configurações do navegador e toque novamente.",
  "sem-fala": "Nenhum som captado. Toque no microfone e fale novamente.",
  rede: "Não foi possível interpretar a fala agora. Tente novamente ou preencha manualmente.",
  outro: "Não foi possível captar o áudio. Tente novamente ou preencha manualmente.",
} as const;

/**
 * Microfone do check-out. Grava, para ao toque (ou aos 55 s) e entrega o rascunho a `aoRascunho`. Sem sinal, o áudio vai para a fila do
 * campo e `aviso` diz isso. O texto ouvido nunca vira ação: só campos que a pessoa confere.
 */
export function useVisitaDitada(o: { escopo: Escopo | undefined; visitaId: string | undefined; clienteNome?: string; online: boolean; aoRascunho: (r: RascunhoDitado) => void }) {
  const [estado, setEstado] = useState<EstadoDitado>("parado");
  const [erro, setErro] = useState("");
  const [aviso, setAviso] = useState("");
  const rec = useRef<Reconhecedor | null>(null);
  const ultimo = useRef<{ audio: Blob; ms: number } | null>(null);
  const recebido = useRef<RascunhoDitado | null>(null);
  const falha = useRef<unknown>(null);
  const limite = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const aoRascunho = useRef(o.aoRascunho);
  aoRascunho.current = o.aoRascunho;
  const onlineRef = useRef(o.online);
  onlineRef.current = o.online;
  const suportado = podeGravarAudio();

  const parar = useCallback(() => {
    clearTimeout(limite.current);
    if (!rec.current) return;
    setEstado((s) => (s === "ouvindo" ? "entendendo" : s));
    rec.current.parar();
  }, []);

  const iniciar = useCallback(async () => {
    if (estado !== "parado") return;
    if (!podeGravarAudio()) return setErro("Este aparelho não grava áudio. Preencha manualmente.");
    setErro("");
    setAviso("");
    ultimo.current = null;
    recebido.current = null;
    falha.current = null;
    const transporte: Transporte = {
      transcrever: async (audio, ms) => {
        ultimo.current = { audio, ms };
        if (!onlineRef.current) throw new TypeError("Failed to fetch"); // sem sinal: o áudio vai para a fila (abaixo)
        try {
          recebido.current = await enviarAudioDitado(audio, audio.type, ms);
        } catch (x) {
          falha.current = x;
          throw x;
        }
        return recebido.current.texto || " ";
      },
    };
    const r = reconhecedorServidor(transporte);
    if (!r) return setErro("Este aparelho não grava áudio. Preencha manualmente.");
    rec.current = r;
    setEstado("ouvindo");
    await r.iniciar({
      aoFinal: () => {
        if (recebido.current) aoRascunho.current(recebido.current);
      },
      aoErro: (m) => {
        const x = falha.current;
        // o servidor recusou (transcrição desligada, limite por minuto, áudio fora do aceito): diz o motivo e não guarda o áudio
        if (m === "rede" && ehStatus(x, 400, 401, 403, 404, 409, 413, 415, 422, 429) && x instanceof Error) return setErro(x.message || MSG_ERRO.rede);
        if (m === "rede" && ultimo.current && o.escopo && o.visitaId) {
          // sem sinal (ou o servidor caiu): o áudio fica na fila do campo e é entendido quando o sinal voltar
          const { audio, ms } = ultimo.current;
          void enfileirarDitado(o.escopo, { visita_id: o.visitaId, cliente_nome: o.clienteNome, audio, duracao_ms: ms })
            .then(() => setAviso("Sem conexão: a fala foi salva neste aparelho. Após a reconexão, os campos são preenchidos e você é avisado aqui. Também é possível preencher manualmente."))
            .catch(() => setErro("Sem conexão e não foi possível salvar a fala neste aparelho. Preencha manualmente."));
          return;
        }
        setErro(MSG_ERRO[m]);
      },
      aoFim: () => {
        clearTimeout(limite.current);
        setEstado("parado");
      },
    });
    limite.current = setTimeout(() => rec.current?.parar(), DURACAO_MAX_MS);
  }, [estado, o.escopo, o.visitaId, o.clienteNome]);

  const cancelar = useCallback(() => {
    clearTimeout(limite.current);
    rec.current?.cancelar();
    setEstado("parado");
  }, []);
  useEffect(() => () => {
    clearTimeout(limite.current);
    rec.current?.cancelar();
  }, []);

  return { estado, erro, aviso, suportado, iniciar, parar, cancelar, limparAviso: () => setAviso("") };
}
