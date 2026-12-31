import { expect, test } from "@playwright/test";
import { conferirLayout, criarDono, entrarNoConsole, irPara } from "./helpers/console";
import { TEMPO } from "./helpers/tempos";

// Grupo «Desenvolvimento» do console: telas ainda provisórias. Quem entregar uma área tira a linha dela daqui e cobre a tela no próprio spec.
const PROVISORIAS = ["Lotes e publicações", "GitHub", "Issues do GitHub", "Atualizações"];

test("as telas de Desenvolvimento abrem pelo menu e cabem na janela", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  for (const titulo of PROVISORIAS) {
    await irPara(page, new RegExp(`^${titulo}$`));
    await expect(page.getByRole("heading", { level: 1, name: titulo, exact: true })).toBeVisible();
    await expect(page.getByText("Área ainda não disponível")).toBeVisible();
    await conferirLayout(page, info, titulo);
  }
});
