import { mkdirSync, rmSync, writeFileSync, existsSync, readdirSync, statSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { API_BASE } from "./ambiente";

// O número de WhatsApp da plataforma no provedor simulado é UM por API (estado global). Os testes que o derrubam (escrita) não podem
// rodar junto com os que precisam dele de pé (leitura) em outro worker/perfil: uma trava de leitores e escritor entre processos, por pilha de E2E.
// Trava esquecida (processo morto) vale 10 minutos.
const VALE_MS = 10 * 60_000;
const raiz = join(tmpdir(), "nitrous-e2e-wa-" + (API_BASE || "local").replace(/[^a-z0-9]+/gi, "_"));
const escritor = join(raiz, "escritor");
const leitores = join(raiz, "leitores");
const dormir = (ms: number) => new Promise((r) => setTimeout(r, ms + Math.random() * 100));
const velho = (p: string) => { try { return Date.now() - statSync(p).mtimeMs > VALE_MS; } catch { return false; } };

export type Trava = () => void;

/** Espera a vez e devolve a função que solta a trava. `escrita` = o teste derruba o número (exclusivo); senão só precisa dele conectado (compartilhado). */
export async function travarWhatsApp(escrita: boolean, id: string, limiteMs = 15 * 60_000): Promise<Trava> {
  mkdirSync(leitores, { recursive: true });
  const meu = join(leitores, id.replace(/[^a-z0-9]+/gi, "_"));
  const fim = Date.now() + limiteMs;
  while (Date.now() < fim) {
    if (escrita) {
      if (existsSync(escritor) && velho(escritor)) rmSync(escritor, { recursive: true, force: true });
      let tomou = false;
      try { mkdirSync(escritor); tomou = true; } catch { /* outro escritor */ }
      if (tomou) {
        // espera os leitores atuais terminarem (novos já não entram: o escritor está tomado)
        while (Date.now() < fim) {
          const ativos = readdirSync(leitores).filter((f) => !velho(join(leitores, f)));
          if (ativos.length === 0) return () => rmSync(escritor, { recursive: true, force: true });
          await dormir(300);
        }
        rmSync(escritor, { recursive: true, force: true });
        break;
      }
    } else if (!existsSync(escritor) || velho(escritor)) {
      writeFileSync(meu, String(Date.now()));
      if (!existsSync(escritor)) return () => rmSync(meu, { force: true });
      rmSync(meu, { force: true }); // um escritor entrou no meio: volta à fila
    }
    await dormir(300);
  }
  throw new Error("trava do WhatsApp simulado: esperou tempo demais pela vez");
}
