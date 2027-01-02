import { mkdirSync, rmSync, writeFileSync, existsSync, readdirSync, statSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { API_BASE } from "./ambiente";

// Estado global da pilha de E2E (um por API): os testes que o mudam (escrita) não podem rodar junto com os que precisam dele (leitura)
// em outro worker ou perfil. Trava de leitores e escritor entre processos.
// Trava esquecida (processo morto) vale 10 minutos.
const VALE_MS = 10 * 60_000;
const dormir = (ms: number) => new Promise((r) => setTimeout(r, ms + Math.random() * 100));
const velho = (p: string) => { try { return Date.now() - statSync(p).mtimeMs > VALE_MS; } catch { return false; } };  // data-real: idade da trava esquecida, medida no relógio da máquina

export type Trava = () => void;

/** Espera a vez e devolve a função que solta a trava. `escrita` = o teste muda o estado global (exclusivo); senão só depende dele (compartilhado). */
export async function travar(nome: string, escrita: boolean, id: string, limiteMs = 15 * 60_000): Promise<Trava> {
  const raiz = join(tmpdir(), `nitrous-e2e-${nome}-` + (API_BASE || "local").replace(/[^a-z0-9]+/gi, "_"));
  const escritor = join(raiz, "escritor");
  const leitores = join(raiz, "leitores");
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
      writeFileSync(meu, String(Date.now())); // data-real: marca de quando a trava foi tomada
      if (!existsSync(escritor)) return () => rmSync(meu, { force: true });
      rmSync(meu, { force: true }); // um escritor entrou no meio: volta à fila
    }
    await dormir(300);
  }
  throw new Error(`trava «${nome}»: esperou tempo demais pela vez`);
}
