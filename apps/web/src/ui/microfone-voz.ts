// A parte do microfone que só baixa quando há um microfone na tela (ver `ui/Microfone.tsx`).
import { msgFixa } from "../lib/erro";
import { api } from "../lib/session";
import { reconhecedorNavegador, reconhecedorServidor } from "../lib/voz";
import { AVISOS_DITADO, criarDitado, type MotivoDitado } from "../lib/ditado";

/** Transcrição no servidor (aparelho sem reconhecimento de voz): o mesmo endpoint, permissão e limites do Assistente. */
// acao-sem-aviso:ok a recusa chega a `aoErro` do reconhecedor (lib/voz.ts) e vira o aviso do microfone
const transcrever = async (audio: Blob, ms: number) => {
  const r = await api.call(api.client.POST("/ia/transcrever", { params: { query: { duracao_ms: Math.round(ms) } }, body: audio, bodySerializer: (b: unknown) => b as BodyInit, headers: { "Content-Type": audio.type || "audio/webm" } } as never));
  return (r as { texto: string }).texto;
};

export const avisoDaFalha = (motivo: MotivoDitado, erro?: unknown) =>
  erro ? msgFixa(erro, "Não foi possível transcrever o áudio. Tente novamente ou digite a busca.") : AVISOS_DITADO[motivo];

export const ditadoDaBusca = (servidor: boolean, saidas: Omit<Parameters<typeof criarDitado>[0], "reconhecedor">) =>
  criarDitado({ ...saidas, reconhecedor: () => (servidor ? reconhecedorServidor({ transcrever }) : reconhecedorNavegador()) });
