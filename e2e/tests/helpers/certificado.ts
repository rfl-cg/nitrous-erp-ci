import { execFileSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { caminhoDoRepo } from "./arquivos";

// O certificado A1 de teste e as fixtures de e2e/fixtures/ num lugar só (TEST-60). O openssl vem do PATH; a pasta temporária nasce e some aqui dentro.
// Escrever `openssl` ou `mkdtempSync` num spec reprova (scripts/lib/roteiros/certificado.mjs).

/** CNPJ do titular do A1 de teste: o mesmo de `empresaDeBanco` e das empresas dos specs fiscais. */
const CNPJ_TESTE = "11222333000181";
const SENHA_PADRAO = "teste-nitrous-a1";

export type CertificadoA1 = { buffer: Buffer; base64: string; senha: string };

/** A1 (.pfx) autoassinado, só de teste: serve ao emissor simulado da API. O titular é «EMPRESA DE TESTE:<cnpj>» (11222333000181 se não vier outro). */
export function certificadoA1Teste({ senha = SENHA_PADRAO, cnpj = CNPJ_TESTE }: { senha?: string; cnpj?: string } = {}): CertificadoA1 {
  const pasta = mkdtempSync(join(tmpdir(), "nitrous-a1-"));
  const key = join(pasta, "key.pem");
  const cert = join(pasta, "cert.pem");
  const pfx = join(pasta, "cert.pfx");
  try {
    execFileSync("openssl", ["req", "-x509", "-newkey", "rsa:2048", "-nodes", "-keyout", key, "-out", cert, "-days", "2", "-subj", `/CN=EMPRESA DE TESTE:${cnpj}`], { stdio: "ignore" });
    execFileSync("openssl", ["pkcs12", "-export", "-out", pfx, "-inkey", key, "-in", cert, "-passout", `pass:${senha}`], { stdio: "ignore" });
    const buffer = readFileSync(pfx);
    return { buffer, base64: buffer.toString("base64"), senha };
  } finally {
    rmSync(pasta, { recursive: true, force: true });
  }
}

/** Caminho de e2e/fixtures/<nome> (para `setInputFiles`). */
export const caminhoDaFixture = (nome: string) => caminhoDoRepo("e2e", "fixtures", nome);

/** Texto de e2e/fixtures/<nome> (para mandar o conteúdo pela API). */
export const lerFixture = (nome: string) => readFileSync(caminhoDaFixture(nome), "utf8");
