import { test, expect } from '@playwright/test';
import { perfil } from "./helpers/perfil";
import { definirQtdEstoque } from "./helpers/estoque-celular";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { aplicarTema, emTodasAsLarguras } from "./helpers/layout";
import { usarServidorDeDesenvolvimento } from "./helpers/ambiente";

// I-19: este spec importa /src/... (só existe no Vite dev); a CI serve o resto pelo build de produção.
usarServidorDeDesenvolvimento(test);

test('impressão preserva desktop e oferece folha no toque', async ({ page }, info) => {
  await page.goto('/login');
  await page.evaluate(async () => {
    (window as any).__prints = 0;
    window.print = () => { (window as any).__prints++; };
    const { imprimirDocumento } = await import(/* @vite-ignore */ '/src/lib/documentos.ts');
    const button = document.createElement('button'); button.textContent = 'Documento teste';
    button.onclick = () => imprimirDocumento(); document.body.append(button);
  });
  await page.getByRole('button', { name: 'Documento teste', exact: true }).click();
  if (perfil(info).toque) {
    const sheet = page.getByRole('dialog', { name: 'Imprimir e compartilhar' });
    await expect(sheet).toBeVisible();
    for (const theme of ['light', 'dark']) {
      await aplicarTema(page, theme);
      await sheet.screenshot({ path: info.outputPath(`m15-${info.project.name}-${theme}.png`) });
      const box = (await sheet.boundingBox())!;
      expect(box.x).toBeGreaterThanOrEqual(0);
      expect(box.x + box.width).toBeLessThanOrEqual(page.viewportSize()!.width + 1);
    }
    await sheet.getByRole('button', { name: 'Imprimir / salvar PDF' }).click();
  }
  await expect.poll(() => page.evaluate(() => (window as any).__prints)).toBe(1);
});

test('compartilhamento nativo, cancelamento e alternativa de cópia', async ({ page }) => {
  await page.goto('/login');
  const result = await page.evaluate(async () => {
    const { compartilhar } = await import(/* @vite-ignore */ '/src/lib/format.ts');
    let shares = 0; let copied = '';
    Object.defineProperty(navigator, 'share', { configurable: true, value: async () => { shares++; } });
    await compartilhar({ text: 'https://exemplo.nitrous.test/p/token' });
    Object.defineProperty(navigator, 'share', { configurable: true, value: async () => { throw new DOMException('Cancelado', 'AbortError'); } });
    const cancel = await compartilhar({ text: 'cancelado' });
    Object.defineProperty(navigator, 'share', { configurable: true, value: undefined });
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: async (s: string) => { copied = s; } } });
    await compartilhar({ text: 'https://exemplo.nitrous.test/p/token' });
    return { shares, cancel, copied };
  });
  expect(result).toEqual({ shares: 1, cancel: '', copied: 'https://exemplo.nitrous.test/p/token' });
});


test('lote mantém dois XML e mensagem de erro em UTF-8', async ({ page }, info) => {
  test.skip(!perfil(info).toque, 'Folha de toque');
  await page.goto('/login');
  await page.evaluate(async () => {
    const { salvarArquivo } = await import(/* @vite-ignore */ '/src/lib/format.ts');
    salvarArquivo(new Blob(['<a/>']), 'primeiro.xml');
    salvarArquivo(new Blob(['<b/>']), 'segundo.xml');
    Object.defineProperty(navigator, 'canShare', { configurable: true, value: () => true });
    Object.defineProperty(navigator, 'share', { configurable: true, value: async () => { throw new Error('falha'); } });
  });
  const sheet = page.getByRole('dialog', { name: 'Imprimir e compartilhar' });
  for (const nome of ['primeiro.xml', 'segundo.xml']) {
    const download = page.waitForEvent('download');
    await sheet.getByRole('button', { name: `Baixar ${nome}`, exact: true }).click();
    expect((await download).suggestedFilename()).toBe(nome);
  }
  await sheet.getByRole('button', { name: 'Compartilhar', exact: true }).click();
  await expect(sheet.getByRole('status')).toHaveText('Não foi possível compartilhar. Tente novamente.');
});

test('fechar conclui o documento e permite reabrir; impressão executa no toque', async ({ page }, info) => {
  test.skip(!perfil(info).toque, 'Folha de toque');
  await page.goto('/login');
  await page.evaluate(async () => {
    const { imprimirDocumento } = await import(/* @vite-ignore */ '/src/lib/documentos.ts');
    (window as any).__fechados = 0;
    (window as any).__gesto = false;
    const button = document.createElement('button'); button.textContent = 'Abrir documento';
    button.onclick = () => imprimirDocumento(undefined, () => { (window as any).__fechados++; });
    let noClique = false;
    document.addEventListener('click', () => { noClique = true; }, true);
    document.addEventListener('click', () => { noClique = false; });
    window.print = () => { (window as any).__gesto = noClique; };
    document.body.append(button);
  });
  const sheet = page.getByRole('dialog', { name: 'Imprimir e compartilhar' });
  await page.getByRole('button', { name: 'Abrir documento', exact: true }).click();
  await sheet.getByRole('button', { name: 'Fechar', exact: true }).click();
  await expect.poll(() => page.evaluate(() => (window as any).__fechados)).toBe(1);
  await page.getByRole('button', { name: 'Abrir documento', exact: true }).click();
  await sheet.getByRole('button', { name: 'Imprimir / salvar PDF' }).click();
  await expect.poll(() => page.evaluate(() => (window as any).__fechados)).toBe(2);
  expect(await page.evaluate(() => (window as any).__gesto)).toBe(true);
});


test('transferência aguarda a folha e etiquetas podem imprimir após cancelar', async ({ page }, info) => {
  test.skip(!perfil(info).toque, 'Fluxos no toque');
  const email = emailUnico('m15', info);
  await cadastrarEmpresa(page, 'Documentos M15', email, { nome: 'Admin M15' });
  const login = await page.request.post('/v1/auth/login', { data: { email, senha: SENHA } });
  expect(login.ok()).toBeTruthy();
  const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const lojas = await (await page.request.get('/v1/lojas', { headers })).json();
  const produto = await page.request.post('/v1/produtos', { headers, data: { nome: 'Produto M15', custo: '10,00', lojas: [{ loja_id: lojas[0].id, atual: '8' }] } });
  expect(produto.ok(), await produto.text()).toBeTruthy();
  const loja = await page.request.post('/v1/lojas', { headers, data: { nome: 'Destino M15' } });
  expect(loja.ok(), await loja.text()).toBeTruthy();
  await page.goto('/estoque/transferencias/nova');
  await page.getByRole('button', { name: 'Buscar produto por nome, código ou leitor', exact: true }).click();
  const busca = page.getByRole('dialog', { name: 'Buscar produto por nome, código ou leitor', exact: true });
  await busca.getByRole('textbox').fill('Produto M15');
  await page.getByRole('option', { name: /Produto M15/ }).first().click();
  await definirQtdEstoque(page, perfil(info).celular, 'Produto M15', '1');
  if (perfil(info).celular) {
    // no celular «Salvar e imprimir» está em «Mais ações» e passa pela folha de confirmação
    await page.getByRole('button', { name: 'Mais ações', exact: true }).click();
    await page.getByRole('button', { name: 'Salvar e imprimir', exact: true }).click();
    await page.getByTestId('folha-confirmar-transferencia').getByTestId('confirmar-transferencia').click();
  } else {
    await page.getByRole('button', { name: 'Salvar e imprimir', exact: true }).click();
  }
  const sheet = page.getByRole('dialog', { name: 'Imprimir e compartilhar' });
  await expect(sheet).toBeVisible();
  await expect(page).toHaveURL(/transferencias\/nova$/);
  await page.evaluate(() => { window.print = () => { (window as any).__urlImpressa = location.pathname; }; });
  await sheet.getByRole('button', { name: 'Imprimir / salvar PDF' }).click();
  expect(await page.evaluate(() => (window as any).__urlImpressa)).toContain('/transferencias/nova');
  await expect(page).toHaveURL(/transferencias$/);
  await page.goto('/itens/etiquetas');
  await page.getByRole('tab', { name: 'Modelos', exact: true }).click();
  await page.getByTestId('novo-modelo').click();
  await page.getByTestId('nome-modelo').fill('Modelo M15');
  await page.getByTestId('salvar-modelo').click();
  await expect(page.locator('text="Modelo M15" >> visible=true').first()).toBeVisible();
  await page.getByRole('tab', { name: 'Gerar etiquetas' }).click();
  await page.getByLabel('Quantidade de etiquetas de Produto M15').fill('1');
  await page.getByTestId('imprimir-etiquetas').click();
  await expect(sheet).toBeVisible();
  await sheet.getByRole('button', { name: 'Fechar', exact: true }).click();
  await expect.poll(() => page.evaluate(() => Array.from(document.head.querySelectorAll('style')).some(s => s.textContent?.startsWith('@page { size:')))).toBe(false);
  await page.getByTestId('imprimir-etiquetas').click();
  await expect(sheet).toBeVisible();
});


test('desktop mantém impressão direta em 1920 e 1366 px nos dois temas', async ({ page }, info) => {
  test.skip(perfil(info).toque, 'Computador');
  await page.goto('/login');
  await page.evaluate(async () => {
    const { imprimirDocumento } = await import(/* @vite-ignore */ '/src/lib/documentos.ts');
    (window as any).__diretas = 0;
    window.print = () => { (window as any).__diretas++; };
    const button = document.createElement('button'); button.textContent = 'Impressão direta';
    button.onclick = () => imprimirDocumento(); document.body.append(button);
  });
  let total = 0;
  await emTodasAsLarguras(page, async () => {
    await page.getByRole('button', { name: 'Impressão direta', exact: true }).click();
    await expect(page.getByRole('dialog', { name: 'Imprimir e compartilhar' })).toHaveCount(0);
    expect(await page.evaluate(() => (window as any).__diretas)).toBe(++total);
  }, { larguras: [1920, 1366], altura: 1080 });
});
