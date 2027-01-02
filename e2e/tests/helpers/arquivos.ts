import { readFileSync } from "node:fs";
import { readFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";
import type { Download } from "@playwright/test";

// Ler arquivo num lugar só (TEST-71): os do repositório e os que o navegador baixou. A raiz do repositório vem do próprio arquivo (`import.meta.url`),
// não do `process.cwd()`: o spec lê o mesmo arquivo seja qual for a pasta de onde o Playwright foi chamado.
// `new URL(…, import.meta.url)` e `readFileSync("../…")` fora daqui (e do `certificado.ts`, dono do `caminhoDaFixture`) reprovam (scripts/lib/roteiros/arquivos.mjs).

/** Caminho absoluto de um arquivo do repositório: `caminhoDoRepo("e2e", "fixtures", "inter-teste.crt")`. */
export const caminhoDoRepo = (...partes: string[]): string => fileURLToPath(new URL(`../../../${partes.join("/")}`, import.meta.url));

/** Texto (UTF-8) de um arquivo do repositório: `lerDoRepo("apps", "web", "src", "pages", "fiscal", "NotaForm.tsx")`. */
export const lerDoRepo = (...partes: string[]): string => readFileSync(caminhoDoRepo(...partes), "utf8");

/** Bytes de um arquivo do repositório (para `setInputFiles` e envio de arquivo binário). */
export const lerBrutoDoRepo = (...partes: string[]): Buffer => readFileSync(caminhoDoRepo(...partes));

/** Conteúdo do arquivo que o navegador baixou: texto na codificação dada (`"utf8"`, `"latin1"`…) ou, sem ela, os bytes. Falha se o download não chegou ao disco. */
export async function lerDownload(download: Download): Promise<Buffer>;
export async function lerDownload(download: Download, codificacao: BufferEncoding): Promise<string>;
export async function lerDownload(download: Download, codificacao?: BufferEncoding): Promise<string | Buffer> {
  const caminho = await download.path();
  if (!caminho) throw new Error("o download não chegou ao disco");
  return codificacao ? readFile(caminho, codificacao) : readFile(caminho);
}
