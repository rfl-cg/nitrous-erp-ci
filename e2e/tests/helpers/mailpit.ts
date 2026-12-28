import { expect, type APIRequestContext } from "@playwright/test";
import { emailUnico } from "./unico";
import { MAILPIT_URL as mailpit } from "./ambiente";

/** Destinatário único para conferir no Mailpit (TEST-37: o gerador é o `emailUnico`). */
export const destinatarioUnico = (prefixo: string): string => emailUnico(prefixo);

/** O que a busca do Mailpit devolve de cada mensagem (só os campos que os specs leem). */
export type ResumoDoEmail = { ID: string; Subject: string; From: { Address: string; Name: string } };

/** O que o Mailpit devolve de uma mensagem inteira (`GET /api/v1/message/{id}`): o texto, os anexos e o assunto. */
export type MensagemDoEmail = {
  ID: string;
  Subject: string;
  Text: string;
  HTML: string;
  From: { Address: string; Name: string };
  Attachments: { ContentType: string; FileName: string }[];
};

/** Consulta somente o destinatário deste teste, sem apagar mensagens de outras pilhas. */
export async function emailsPara(request: APIRequestContext, para: string): Promise<ResumoDoEmail[]> {
  const busca = await request.get(`${mailpit}/api/v1/search`, { params: { query: `to:${para}` } });
  expect(busca.ok(), await busca.text()).toBeTruthy();
  return (await busca.json()).messages ?? [];
}

/** A mensagem inteira (texto, HTML, assunto e anexos), para o spec que lê mais que o texto. */
export async function mensagemDoEmail(request: APIRequestContext, id: string): Promise<MensagemDoEmail> {
  const mensagem = await request.get(`${mailpit}/api/v1/message/${id}`);
  expect(mensagem.ok(), await mensagem.text()).toBeTruthy();
  return mensagem.json();
}

export async function textoDoEmail(request: APIRequestContext, id: string): Promise<string> {
  return (await mensagemDoEmail(request, id)).Text;
}

/** Verifica a ausência durante toda a janela, sem aprovar assim que a busca inicial está vazia. */
export async function esperarSemEmail(request: APIRequestContext, para: string, janelaMs = 2_000) {
  const fim = Date.now() + janelaMs;
  do {
    expect(await emailsPara(request, para)).toHaveLength(0);
    const restante = fim - Date.now();
    if (restante <= 0) break;
    await new Promise((resolve) => setTimeout(resolve, Math.min(200, restante)));
  } while (true);
}
