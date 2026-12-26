import { execFileSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { caminhoDoRepo } from "./arquivos";

// O certificado A1 de teste e as fixtures de e2e/fixtures/ num lugar só (TEST-60). O openssl vem do PATH; a pasta temporária nasce e some aqui dentro.
// Escrever `openssl` ou `mkdtempSync` num spec reprova (scripts/lib/roteiros/certificado.mjs).

/** CNPJ do titular do A1 de teste: o mesmo de `empresaDeBanco` e das empresas dos specs fiscais. */
const CNPJ_TESTE = "11222333000181";
const SENHA_PADRAO = "teste-nitrous-a1";

export type CertificadoA1 = { buffer: Buffer; base64: string; senha: string };

/**
 * A1 (.pfx) autoassinado, só de teste: serve ao emissor simulado da API. O titular é «EMPRESA DE TESTE:<cnpj>» (11222333000181 se não vier outro).
 * Sem `validade`, vale por 2 dias a partir de agora; com ela (datas fixas «AAAAMMDDHHMMSSZ»), serve para o certificado vencido.
 */
export function certificadoA1Teste({ senha = SENHA_PADRAO, cnpj = CNPJ_TESTE, validade }: { senha?: string; cnpj?: string; validade?: { de: string; ate: string } } = {}): CertificadoA1 {
  const pasta = mkdtempSync(join(tmpdir(), "nitrous-a1-"));
  const key = join(pasta, "key.pem");
  const cert = join(pasta, "cert.pem");
  const pfx = join(pasta, "cert.pfx");
  try {
    const sujeito = ["-subj", `/CN=EMPRESA DE TESTE:${cnpj}`];
    const chave = ["-newkey", "rsa:2048", "-nodes", "-keyout", key];
    if (!validade) {
      execFileSync("openssl", ["req", "-x509", ...chave, "-out", cert, "-days", "2", ...sujeito], { stdio: "ignore" });
    } else {
      // o `req` só aceita «daqui a N dias»; o `ca -selfsign` aceita as duas datas em qualquer OpenSSL 3
      const [pedido, conf, indice] = ["pedido.csr", "ca.cnf", "index.txt"].map((n) => join(pasta, n));
      writeFileSync(indice, "");
      writeFileSync(conf, `[ca]\ndefault_ca=teste\n[teste]\ndatabase=${indice}\nnew_certs_dir=${pasta}\nrand_serial=yes\ndefault_md=sha256\npolicy=livre\n[livre]\ncommonName=supplied\n`);
      execFileSync("openssl", ["req", "-new", ...chave, "-out", pedido, ...sujeito], { stdio: "ignore" });
      execFileSync("openssl", ["ca", "-batch", "-selfsign", "-notext", "-config", conf, "-keyfile", key, "-in", pedido, "-out", cert, "-startdate", validade.de, "-enddate", validade.ate], { stdio: "ignore" });
    }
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
