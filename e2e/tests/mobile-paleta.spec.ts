import { test, expect } from '@playwright/test';
import { perfil } from "./helpers/perfil";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { conferirAlturaDeToque, emTodasAsLarguras } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";
import { ehCelular } from "./helpers/navegacao";

test('paleta preserva comandos e oferece busca por toque', async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxo);
  await cadastrarEmpresa(page, 'Paleta M08', emailUnico('paleta', info), { nome: 'Admin Paleta' });
  const trigger = page.getByTestId('busca-global');
  await trigger.click();
  const dialog = page.getByRole('dialog', { name: 'Paleta de comandos' });
  await expect(dialog).toBeVisible();
  const touch = perfil(info).toque;
  await emTodasAsLarguras(page, async ({ width, tema: theme }) => {
    // Aguarda a abertura antes de medir a posição final da folha.
    await dialog.evaluate(async el => {
      await Promise.all(el.getAnimations({ subtree: true }).map(animation => animation.finished));
    });
    const box = (await dialog.boundingBox())!;
    // Tolerância de subpixel: a largura medida pode vir como 579.97 em vez de 580.
    expect(Math.abs(box.width - (touch ? width : 580))).toBeLessThan(1);
    if (touch) {
      expect(box.y).toBe(0);
      await expect(dialog.getByLabel('Busca global')).toHaveCSS('font-size', '16px');
      conferirAlturaDeToque((await dialog.getByRole('button', { name: 'Novo cliente', exact: true }).boundingBox())!.height);
    }
    await page.screenshot({ path: info.outputPath(`paleta-${width}-${theme}.png`) });
  }, { larguras: touch ? [info.project.use.viewport!.width] : [1920, 1366], redimensionar: !touch });
  await expect(dialog.locator('.kbd').first())[touch ? 'toBeHidden' : 'toBeVisible']();
  if (touch) {
    // Exercita os listeners reais da Sheet: teclado reduz a área visível e desloca o viewport.
    const visivel = Math.round(info.project.use.viewport!.height * 0.55);
    await page.evaluate(h => {
      const vv = window.visualViewport!;
      Object.defineProperty(vv, 'height', { configurable: true, value: h });
      vv.dispatchEvent(new Event('resize'));
      Object.defineProperty(vv, 'offsetTop', { configurable: true, value: 24 });
      vv.dispatchEvent(new Event('scroll'));
    }, visivel);
    await expect(page.locator('.sheet-overlay')).toHaveCSS('height', `${visivel}px`);
    await expect(page.locator('.sheet-overlay')).toHaveCSS('top', '24px');
    const fimLista = await dialog.locator('.cmdk-list').evaluate(el => el.getBoundingClientRect().bottom);
    expect(fimLista).toBeLessThanOrEqual(visivel + 24 + 1);
    await page.evaluate(() => {
      const vv = window.visualViewport!;
      Reflect.deleteProperty(vv, 'height');
      Reflect.deleteProperty(vv, 'offsetTop');
      vv.dispatchEvent(new Event('resize'));
      vv.dispatchEvent(new Event('scroll'));
    });
    await page.goBack(); await expect(dialog).toBeHidden();
    await trigger.click();
    await dialog.evaluate(async el => {
      await Promise.all(el.getAnimations({ subtree: true }).map(animation => animation.finished));
    });
    if (await ehCelular(page)) {
      // no celular a busca é uma tela (CEL-01): sai pela seta «Voltar», sem alça para arrastar
      const voltar = dialog.getByRole('button', { name: 'Voltar' });
      conferirAlturaDeToque((await voltar.boundingBox())!.height);
      await voltar.click();
    } else {
      const handle = dialog.getByRole('button', { name: 'Arrastar para fechar' });
      const box = (await handle.boundingBox())!;
      conferirAlturaDeToque(box.height);
      await page.mouse.move(box.x + 30, box.y + 20); await page.mouse.down();
      await page.mouse.move(box.x + 30, box.y + 140, { steps: 8 }); await page.mouse.up();
    }
    await expect(dialog).toBeHidden(); await trigger.click();
  } else {
    await page.keyboard.press('Escape'); await page.keyboard.press('Control+k');
  }
  await dialog.getByLabel('Busca global').fill('Fornecedores');
  await dialog.getByText('Fornecedores', { exact: true }).click();
  await expect(page).toHaveURL(/\/cadastros\/fornecedores$/);
});
