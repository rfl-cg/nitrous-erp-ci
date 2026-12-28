// A busca de cliente do campo (TEST-91, igualada ao servidor no ROB-93): o mesmo texto que `buscaTexto` do servidor indexa
// (cadastros/pessoas.go:361) e todas as palavras contidas nele, em qualquer ordem, sem acento. Sem `session` nem IndexedDB, para carregar no Node.
import { digits, formatDoc } from "../../lib/format";
import { palavrasDe, plano } from "./busca";
import type { ClienteCampo } from "./cliente";

/**
 * Nome, razão social, documento (cru e formatado), telefone e celular em dígitos e código, como o `buscaTexto` do servidor.
 * `fones` (telefone e celular do cadastro, cada um já em dígitos e separados por espaço) e `codigo` vêm do cache do aparelho.
 * O e-mail fica de fora: o `CampoCliente` do cache não o traz (PENDENCIAS.md, ROB-93).
 */
export type ClienteBuscavel = ClienteCampo & { bairro?: string; fones?: string; codigo?: number | string };

export const textoDoCliente = (c: ClienteBuscavel) =>
  plano([c.nome, c.razaoSocial, c.documento, c.documentoFormatado ?? formatDoc(c.documento), digits(c.telefone), c.fones, c.codigo].filter((p) => p !== undefined && p !== "").join(" "));

/** As palavras já separadas (`palavrasDe`) contra o texto pronto (`textoDoCliente`): todas contidas, como `busca.Todas("p.busca", …)` no servidor (pessoas.go:519). `palavrasDe` já corta em 8 palavras de 64 letras, como `busca.Termos` (ROB-96). */
export const casaPalavras = (texto: string, palavras: string[]) => palavras.every((p) => texto.includes(p));

/** Todas as palavras (inclusive número) têm de estar contidas no texto do cliente, como `busca.Todas("p.busca", …)` no servidor (pessoas.go:519). */
export function casaCliente(c: ClienteBuscavel, termo: string): boolean {
  const palavras = palavrasDe(termo);
  return !palavras.length || casaPalavras(textoDoCliente(c), palavras);
}
