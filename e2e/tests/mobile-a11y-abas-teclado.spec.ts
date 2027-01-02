import { expect, test } from "@playwright/test";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// A11Y-28: abas pelo teclado (WAI-ARIA, ativação automática): setas, Home e End mudam a aba e levam o foco junto, e só a
// selecionada entra na ordem do Tab. Cobre uma lista feita à mão (relatórios do fluxo de caixa) e o `Tabs` que troca de rota
// (abas do Financeiro), em que a tela de destino monta outra lista e o foco precisa voltar à aba escolhida.
// O arquivo se chama `mobile-…` para rodar também nos perfis de toque (tablet com teclado).

test("fluxo de caixa: setas, Home e End nas abas do relatório e nas do Financeiro", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  await cadastrarEmpresa(page, "Abas Teclado A11Y", emailUnico("a11y.abas", info), { nome: "Admin Abas" });
  await page.goto("/financeiro/fluxo-de-caixa");

  const lista = page.getByRole("tablist", { name: "Relatório" });
  const relatorio = (nome: string) => page.getByTestId(`fluxo-aba-${nome}`);
  const conferir = async (nome: string) => {
    await expect(relatorio(nome)).toBeFocused();
    await expect(relatorio(nome)).toHaveAttribute("aria-selected", "true");
    await expect(relatorio(nome)).toHaveAttribute("tabindex", "0");
    await expect(lista.locator('[role="tab"][tabindex="-1"]')).toHaveCount(4);
  };
  await relatorio("saldo").focus();
  await conferir("saldo");
  await page.keyboard.press("ArrowRight");
  await conferir("resumo");
  await page.keyboard.press("End");
  await conferir("demonstrativo");
  await page.keyboard.press("ArrowRight"); // dá a volta
  await conferir("saldo");
  await page.keyboard.press("ArrowLeft");
  await conferir("demonstrativo");
  await page.keyboard.press("Home");
  await conferir("saldo");
  await page.keyboard.press("Tab"); // as outras abas não entram na ordem do Tab
  await expect(lista.locator(":focus")).toHaveCount(0);

  const modulo = (nome: string) => page.getByRole("tab", { name: nome, exact: true });
  // CEL-14B: no celular não há FinTabs no topo da tela (a troca de tela vai pela barra inferior/menu); as abas do relatório acima já foram conferidas
  if (!perfil(info).celular) {
    await modulo("Fluxo de caixa").focus();
    await page.keyboard.press("ArrowLeft");
    await expect(page).toHaveURL(/\/financeiro\/dre(\?|$)/);
    // a rota troca de página só quando o código dela chega: até lá as abas são as da tela antiga, que sai de cena e leva o foco
    await expect(page.getByRole("heading", { name: "DRE gerencial", level: 1 })).toBeVisible();
    await expect(modulo("DRE gerencial")).toHaveAttribute("aria-selected", "true");
    await expect(modulo("DRE gerencial")).toBeFocused();
    await page.keyboard.press("ArrowRight");
    await expect(page).toHaveURL(/\/financeiro\/fluxo-de-caixa(\?|$)/);
    await expect(lista).toBeVisible(); // a tela do fluxo de caixa já trocou a da DRE
    await expect(modulo("Fluxo de caixa")).toHaveAttribute("aria-selected", "true");
    await expect(modulo("Fluxo de caixa")).toBeFocused();
  }

  // «Conciliação bancária» é outra tela: a seta passa por ela sem abrir, e Enter abre
  await page.goto("/financeiro/auxiliares");
  await modulo("Tabelas de rateio").focus();
  await page.keyboard.press("ArrowRight");
  await expect(modulo("Conciliação bancária")).toBeFocused();
  await expect(modulo("Conciliação bancária")).toHaveAttribute("aria-selected", "false");
  await expect(page).toHaveURL(/\/financeiro\/auxiliares(\?|$)/);
  await page.keyboard.press("ArrowRight");
  await expect(modulo("Campos extras")).toBeFocused();
  await expect(modulo("Campos extras")).toHaveAttribute("aria-selected", "true");
  await page.keyboard.press("ArrowLeft");
  await expect(modulo("Conciliação bancária")).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/\/financeiro\/conciliacao(\?|$)/);
});
