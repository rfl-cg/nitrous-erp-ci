import { test } from "@playwright/test";
import { mkdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { TEMPO } from "./tempos";

// Os servidores falsos dos canais (Mercado Livre e Shopee, subidos pela scripts/ci-local.sh) guardam UM estado só e cada spec o zera
// com `/__fake/reset`. Com vários workers, dois specs de canais ao mesmo tempo apagavam a conta e os anúncios um do outro («A conta perdeu o
// acesso», «Nenhum anúncio importado»). Este trava, entre workers, o spec inteiro: um por vez por pilha (a trava é por endereço do falso).
// A trava é um diretório em /tmp (mkdir é atômico); se um worker morrer com ela, passados 15 min ela é tomada.
const VENCE_MS = 15 * 60_000;

export function usaFakesDosCanais() {
  const pilha = `${process.env.E2E_ML_URL ?? ""}|${process.env.E2E_SHOPEE_URL ?? ""}`.replace(/\W+/g, "_");
  const trava = join(tmpdir(), `nitrous-e2e-canais-${pilha}.lock`);
  let minha = false;
  test.beforeAll(async () => {
    test.setTimeout(TEMPO.outro(30 * 60_000)); // espera a vez (cada spec leva alguns minutos)
    for (;;) {
      try {
        mkdirSync(trava);
        writeFileSync(join(trava, "dono"), String(process.pid));
        minha = true;
        return;
      } catch {
        try {
          if (Date.now() - statSync(trava).mtimeMs > VENCE_MS) rmSync(trava, { recursive: true, force: true });
        } catch { /* quem tinha soltou agora */ }
        await new Promise((r) => setTimeout(r, 1000));
      }
    }
  });
  test.afterAll(() => {
    if (minha) rmSync(trava, { recursive: true, force: true });
    minha = false;
  });
}
