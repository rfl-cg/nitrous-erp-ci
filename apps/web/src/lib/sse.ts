// IA-V2-05: leitor de Server-Sent Events para respostas em fluxo (POST com corpo JSON, que o EventSource do navegador não faz).
// Usa o fetch autenticado do cliente da API (renova a sessão e trata 401/403 como as outras chamadas).
import { ApiError } from "@nitrous/api-client";
import { api } from "./session";

export type EventoSSE = { evento: string; dados: unknown };

/** Divide um texto de SSE já recebido em eventos completos; o que sobra (evento incompleto) volta em `resto`. */
export function lerEventosSSE(buffer: string): { eventos: EventoSSE[]; resto: string } {
  const partes = buffer.replace(/\r\n/g, "\n").split("\n\n");
  const resto = partes.pop() ?? "";
  const eventos: EventoSSE[] = [];
  for (const bloco of partes) {
    let evento = "message";
    const dados: string[] = [];
    for (const linha of bloco.split("\n")) {
      if (linha.startsWith("event:")) evento = linha.slice(6).trim();
      else if (linha.startsWith("data:")) dados.push(linha.slice(5).replace(/^ /, ""));
    }
    if (!dados.length) continue;
    try { eventos.push({ evento, dados: JSON.parse(dados.join("\n")) }); } catch { /* evento malformado: ignora */ }
  }
  return { eventos, resto };
}

/** Envia o POST e entrega cada evento na ordem. Um status fora de 2xx lança ApiError (problema HTTP); `sinal` aborta a leitura. */
export async function postarSSE(caminho: string, corpo: unknown, aoEvento: (e: EventoSSE) => void, sinal?: AbortSignal): Promise<void> {
  const res = await api.fetch(new Request("/v1" + caminho, { method: "POST", credentials: "include", headers: { "Content-Type": "application/json", Accept: "text/event-stream" }, body: JSON.stringify(corpo), signal: sinal }));
  if (!res.ok) throw await ApiError.daResposta(res);
  if (!res.body) throw new Error("O servidor não enviou a resposta em tempo real.");
  const leitor = res.body.getReader();
  const dec = new TextDecoder();
  let buffer = "";
  for (;;) {
    const { done, value } = await leitor.read();
    if (done) break;
    buffer += dec.decode(value, { stream: true });
    const { eventos, resto } = lerEventosSSE(buffer);
    buffer = resto;
    eventos.forEach(aoEvento);
  }
}
