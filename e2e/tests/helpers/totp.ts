import { createHmac } from "node:crypto";
import type { Page } from "@playwright/test";

const ALFABETO = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";

function base32(s: string): Buffer {
  const limpo = s.toUpperCase().replace(/[^A-Z2-7]/g, "");
  let bits = "";
  for (const c of limpo) bits += ALFABETO.indexOf(c).toString(2).padStart(5, "0");
  const bytes: number[] = [];
  for (let i = 0; i + 8 <= bits.length; i += 8) bytes.push(parseInt(bits.slice(i, i + 8), 2));
  return Buffer.from(bytes);
}

/** Código TOTP (RFC 6238: SHA-1, 6 dígitos, 30 s) de um passo absoluto (`Math.floor(Date.now() / 30_000)` é o passo de agora). */
export function codigoTOTPNoPasso(segredo: string, passo: number): string {
  const msg = Buffer.alloc(8);
  msg.writeBigUInt64BE(BigInt(passo));
  const h = createHmac("sha1", base32(segredo)).update(msg).digest();
  const o = h[h.length - 1] & 0x0f;
  const n = ((h[o] & 0x7f) << 24) | (h[o + 1] << 16) | (h[o + 2] << 8) | h[o + 3];
  return String(n % 1_000_000).padStart(6, "0");
}

/** Código TOTP do passo de agora, com deslocamento opcional em passos. */
export function codigoTOTP(segredo: string, desloc = 0): string {
  return codigoTOTPNoPasso(segredo, Math.floor(Date.now() / 30_000) + desloc);
}

/**
 * Um código que o servidor ainda não viu deste segredo: cada código vale uma vez e o servidor aceita até um passo (30 s) à frente do relógio,
 * então usa sempre o passo de agora + 1 e, depois de usá-lo, o próximo só existe quando o relógio andar (espera 1 s por vez, até 80 vezes).
 * O que já foi usado fica guardado aqui, por segredo, para todos os testes do mesmo processo.
 */
const usados = new Map<string, number>();
/** `reservar` (opcional) toma o passo também entre processos: devolve false se outro já o usou. */
export async function proximoCodigoTOTP(page: Page, segredo: string, reservar: (passo: number) => boolean = () => true): Promise<string> {
  for (let i = 0; i < 80; i++) {
    const passo = Math.floor(Date.now() / 30_000) + 1;
    if (passo > (usados.get(segredo) ?? 0) && reservar(passo)) {
      usados.set(segredo, passo);
      return codigoTOTPNoPasso(segredo, passo);
    }
    await page.waitForTimeout(1000);
  }
  throw new Error("sem código novo");
}
