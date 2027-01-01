import { test, expect, type Page, type TestInfo } from '@playwright/test';
import { perfil } from "./helpers/perfil";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { emTodasAsLarguras } from "./helpers/layout";
import { usarServidorDeDesenvolvimento } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { botaoSalvarCadastro } from './helpers/cadastro';

// I-19: este spec importa /src/... (só existe no Vite dev); a CI serve o resto pelo build de produção.
usarServidorDeDesenvolvimento(test);
// O harness importa módulos do Vite dev (/node_modules/.vite/deps, /src). Na primeira visita o otimizador de dependências pode
// reotimizar e recarregar a página, o que destrói o contexto da avaliação ("Execution context was destroyed") ou derruba o import
// ("Failed to fetch dynamically imported module"). Isso é do servidor de desenvolvimento, não do produto: repete só a montagem do
// harness, e só para esses dois erros (qualquer outro propaga); a falha real das asserções seguintes continua reprovando.
async function resistirAoVite(page: Page, montagem: () => Promise<void>) {
  for (let tentativa = 1; ; tentativa++) {
    try {
      await montagem();
      return;
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      if (tentativa >= 4 || !/Execution context was destroyed|Failed to fetch dynamically imported module/.test(msg)) throw e;
      await page.waitForLoadState('load');
    }
  }
}

test('camadas preservam foco e fecham somente o topo', async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxo);
  // O harness usa componentes reais; recargas do otimizador Vite apagariam sua raiz.
  await page.routeWebSocket('**', ws => ws.close());
  await resistirAoVite(page, async () => {
  await page.goto('/login');
  await page.evaluate(async () => {
    const load = (url: string) => import(/* @vite-ignore */ url);
    const reactModule = await load('/node_modules/.vite/deps/react.js');
    const R = reactModule.default ?? reactModule;
    const client = await load('/node_modules/.vite/deps/react-dom_client.js');
    const { createRoot } = client.default ?? client;
    const { Modal, Popover, ToastProvider, useToast, useConfirm } = await load('/src/ui/ui.tsx');
    const h = R.createElement;
    function Demo() {
      const [open, setOpen] = R.useState(false); const toast = useToast(); const { confirm, node } = useConfirm();
      return h(R.Fragment, null, h('button', { onClick: () => setOpen(true) }, 'Abrir teste'),
        open && h(Modal, { open, onClose: () => setOpen(false), title: 'Camada teste' },
          h('input', { 'aria-label': 'Campo teste' }),
          h(Popover, { trigger: ({ toggle, ref }: any) => h('button', { onClick: toggle, ref }, 'Menu teste') }, () => h('button', null, 'Acao teste')),
          h('button', { onClick: async () => { if (await confirm('Confirmar teste', 'Continuar?')) toast('Confirmado teste'); } }, 'Confirmar acao')), node);
    }
    const host = document.createElement('div'); document.body.append(host); createRoot(host).render(h(R.StrictMode, null, h(ToastProvider, null, h(Demo))));
  });
  });
  const trigger = page.getByRole('button', { name: 'Abrir teste' });
  await trigger.click();
  const dialog = page.getByRole('dialog', { name: 'Camada teste' });
  await expect(dialog).toBeVisible();
  await dialog.hover();
  await page.emulateMedia({ reducedMotion: 'reduce' });
  if (perfil(info).toque) await expect(dialog).toHaveCSS('animation-name', 'none');
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await emTodasAsLarguras(page, async ({ width, tema: theme }) => {
    const box = (await dialog.boundingBox())!;
    expect(box.x).toBeGreaterThanOrEqual(0); expect(box.x + box.width).toBeLessThanOrEqual(width + 1);
    await page.screenshot({ path: info.outputPath(`camadas-${width}-${theme}.png`) });
  }, { larguras: perfil(info).larguras, redimensionar: !(perfil(info).toque) });
  await page.keyboard.press('Tab');
  await expect.poll(() => dialog.evaluate(el => el.contains(document.activeElement))).toBe(true);
  await dialog.getByRole('button', { name: 'Menu teste' }).click();
  await expect(page.getByRole('button', { name: 'Acao teste' })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('button', { name: 'Acao teste' })).toBeHidden();
  await expect(dialog).toBeVisible();
  // Só o toque trava a rolagem; no computador a barra de rolagem e a página não se mexem.
  await expect.poll(() => page.evaluate(() => document.body.style.overflow)).toBe(perfil(info).toque ? 'hidden' : '');
  await dialog.getByRole('button', { name: 'Confirmar acao' }).click();
  const confirm = page.getByRole('dialog', { name: 'Confirmar teste' });
  await expect(confirm).toBeVisible();
  const z = await confirm.evaluate(el => Number(getComputedStyle(el.parentElement!).zIndex));
  expect(z).toBeGreaterThan(await dialog.evaluate(el => Number(getComputedStyle(el.parentElement!).zIndex)));
  for (let i = 0; i < 8; i++) {
    await page.keyboard.press('Tab');
    await expect.poll(() => confirm.evaluate(el => el.contains(document.activeElement))).toBe(true);
  }
  await page.keyboard.press('Escape'); await expect(confirm).toBeHidden(); await expect(dialog).toBeVisible();
  await dialog.getByRole('button', { name: 'Confirmar acao' }).click();
  await page.getByRole('button', { name: 'Confirmar', exact: true }).click();
  await expect(page.getByRole('status').filter({ hasText: 'Confirmado teste' })).toBeVisible();
  await page.keyboard.press('Escape'); await expect(dialog).toBeHidden(); await expect(trigger).toBeFocused();
  await trigger.click();
  if (perfil(info).toque) {
    const handle = dialog.getByRole('button', { name: 'Arrastar para fechar' });
    await handle.hover(); // aguarda a folha terminar de subir antes de medir a alça
    const box = (await handle.boundingBox())!;
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2); await page.mouse.down();
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2 + 120, { steps: 8 }); await page.mouse.up();
  } else await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  if (perfil(info).toque) {
    await trigger.click();
    await page.goBack();
    await expect(dialog).toBeHidden();
    await expect(page).toHaveURL(/\/login$/);
  }
});

async function montar(page: Page, corpo: string) {
  await page.routeWebSocket('**', ws => ws.close());
  await resistirAoVite(page, async () => {
  await page.goto('/login');
  await page.evaluate(async (src) => {
    const load = (url: string) => import(/* @vite-ignore */ url);
    const reactModule = await load('/node_modules/.vite/deps/react.js');
    const R = reactModule.default ?? reactModule;
    const client = await load('/node_modules/.vite/deps/react-dom_client.js');
    const { createRoot } = client.default ?? client;
    const ui = await load('/src/ui/ui.tsx');
    const layers = await load('/src/ui/layers.ts');
    const { router } = await load('/src/router.tsx');
    const dom = await load('/node_modules/.vite/deps/react-dom.js');
    const { flushSync } = dom.default ?? dom;
    const demo = new Function('R', 'ui', 'layers', 'router', 'flushSync', src)(R, ui, layers, router, flushSync);
    const host = document.createElement('div'); document.body.append(host); createRoot(host).render(R.createElement(R.StrictMode, null, R.createElement(demo)));
  }, corpo);
  });
}

// Drawer real + uma "paleta" que usa o mesmo useLayer e as classes reais (.cmdk-overlay) da paleta Ctrl K.
const DRAWER_E_PALETA = `
  const h = R.createElement;
  return function Demo() {
    const [d, setD] = R.useState(false); const [p, setP] = R.useState(false); const ref = R.useRef(null);
    layers.useLayer(p, ref, () => setP(false), false);
    return h(R.Fragment, null,
      h('button', { onClick: () => setD(true) }, 'Abrir drawer'),
      h(ui.Drawer, { open: d, onClose: () => setD(false), label: 'Resumo teste' },
        h('div', { className: 'drawer-head' }, h('div', { className: 'row1' }, h('h2', null, 'Resumo teste'), h('div', { className: 'tools' }, h('button', { className: 'icon-btn', onClick: () => setD(false), 'aria-label': 'Fechar resumo' }, 'x')))),
        h('div', { className: 'drawer-body' }, h('div', { style: { height: 1600 } }, 'conteudo')),
        h('div', { className: 'drawer-foot' }, h('button', { className: 'btn' }, 'Editar'))),
      h('button', { onClick: () => setP(true) }, 'Abrir paleta'),
      h('div', { ref, className: 'cmdk-overlay' + (p ? ' open' : '') }, h('div', { className: 'cmdk', role: 'dialog', 'aria-label': 'Paleta teste' }, h('input', { 'aria-label': 'Busca teste' }))));
  };`;

test('desktop: Esc fecha a paleta antes do Drawer, que fica atrás dela', async ({ page }, info) => {
  test.skip(perfil(info).toque);
  await page.setViewportSize({ width: 1366, height: 900 });
  await montar(page, DRAWER_E_PALETA);
  await page.getByRole('button', { name: 'Abrir drawer' }).click();
  const drawer = page.locator('aside.drawer');
  await expect(drawer).toHaveClass(/open/);
  await page.getByRole('button', { name: 'Abrir paleta' }).click();
  const paleta = page.locator('.cmdk-overlay');
  await expect(paleta).toHaveClass(/open/);
  const z = (l: typeof drawer) => l.evaluate(el => Number(getComputedStyle(el).zIndex));
  expect(await z(drawer)).toBe(40);
  expect(await z(paleta)).toBe(70);
  await page.getByLabel('Busca teste').focus();
  await page.keyboard.press('Escape');
  await expect(paleta).not.toHaveClass(/open/);
  await expect(drawer).toHaveClass(/open/);
  await page.keyboard.press('Escape');
  await expect(drawer).not.toHaveClass(/open/);
});

test('desktop: abrir modal não desloca a página nem trava a rolagem', async ({ page }, info) => {
  test.skip(perfil(info).toque);
  await page.setViewportSize({ width: 1366, height: 700 });
  await montar(page, `
    const h = R.createElement;
    return function Demo() {
      const [o, setO] = R.useState(false);
      return h(R.Fragment, null, h('div', { style: { height: 3000 } }), h('button', { id: 'novo', style: { position: 'fixed', right: 0, top: 0 }, onClick: () => setO(true) }, 'Abrir modal'),
        h(ui.Modal, { open: o, onClose: () => setO(false), title: 'Modal fixo' }, h('input', { 'aria-label': 'Campo' })));
    };`);
  const botao = page.locator('#novo');
  const antes = { box: await botao.boundingBox(), largura: await page.evaluate(() => document.documentElement.clientWidth) };
  await botao.click();
  await expect(page.getByRole('dialog', { name: 'Modal fixo' })).toBeVisible();
  expect(await page.evaluate(() => document.body.style.overflow)).toBe('');
  expect(await page.evaluate(() => document.documentElement.clientWidth)).toBe(antes.largura);
  expect(await botao.boundingBox()).toEqual(antes.box);
});

test('toque: Drawer vira folha com um só cabeçalho, um só X e rodapé fixo', async ({ page }, info) => {
  test.skip(!perfil(info).toque);
  await montar(page, DRAWER_E_PALETA);
  await page.getByRole('button', { name: 'Abrir drawer' }).click();
  const folha = page.getByRole('dialog', { name: 'Resumo teste' });
  await expect(folha).toBeVisible();
  await expect(folha.locator('h2')).toHaveCount(1);
  await expect(folha.locator('header')).toHaveCount(0);
  await expect(folha.getByRole('button', { name: /^Fechar/ })).toHaveCount(1);
  // mede com a folha parada: durante a entrada (sheet-in, 180 ms) as duas leituras pegam posições diferentes da subida
  await folha.evaluate(el => Promise.all(el.getAnimations().map(a => a.finished)));
  const foot = (await folha.locator('.drawer-foot').boundingBox())!;
  const caixa = (await folha.boundingBox())!;
  expect(Math.abs(foot.y + foot.height - (caixa.y + caixa.height))).toBeLessThan(40);
  await expect(folha.locator('.drawer-body')).toHaveCSS('overflow-y', 'auto');
  // o foco inicial não vai para a alça de arrastar
  await expect(folha.getByRole('button', { name: 'Arrastar para fechar' })).not.toBeFocused();
});

test('toque: rota nova de dentro da folha não deixa um voltar a mais', async ({ page }, info) => {
  test.skip(!perfil(info).toque);
  await montar(page, `
    const h = R.createElement;
    return function Demo() {
      const [o, setO] = R.useState(false);
      return h(R.Fragment, null, h('button', { onClick: () => setO(true) }, 'Abrir folha'),
        h(ui.Modal, { open: o, onClose: () => setO(false), title: 'Folha rota' }, h('button', { onClick: () => { history.pushState({}, '', '/login?rota=1'); setO(false); } }, 'Ir')));
    };`);
  await page.getByRole('button', { name: 'Abrir folha' }).click();
  await page.getByRole('button', { name: 'Ir', exact: true }).click();
  await expect(page.getByRole('dialog', { name: 'Folha rota' })).toBeHidden();
  await page.goBack();
  await expect.poll(() => page.url()).toMatch(/\/login$/);
  await expect.poll(() => page.evaluate(() => history.state?.nitrousLayer ?? null)).toBeNull();
});


// Cadastra o cliente, abre o resumo dele no Drawer real da lista e segue o «Editar»: devolve a URL da edição (a entrada da folha, de
// mesma URL da lista, fica no histórico entre as duas).
async function abrirEdicaoPeloDrawer(page: Page, info: TestInfo, antesDaLista = async () => {}) {
  const email = emailUnico("camadas", info);
  await cadastrarEmpresa(page, 'Histórico das camadas', email, { nome: 'Admin Camadas' });
  await page.goto('/cadastros/clientes/novo?completo=1');
  await page.getByTestId('nome').fill('Cliente Histórico');
  await botaoSalvarCadastro(page).click();
  await expect(page.getByRole('heading', { level: 1 })).toContainText('Cliente Histórico');
  await antesDaLista();
  await page.goto('/cadastros/clientes');
  await page.getByText('Cliente Histórico', { exact: true }).click();
  const drawer = page.getByRole('dialog', { name: 'Resumo do cliente' });
  await expect(drawer).toBeVisible();
  await drawer.getByRole('link', { name: 'Editar', exact: true }).click();
  await expect(page).toHaveURL(/\/cadastros\/clientes\/[^/]+\/editar$/);
  return { editar: page.url(), drawer };
}

test('toque: Drawer real permite Voltar e Avançar sem prender o histórico', async ({ page }, info) => {
  // CEL-04: no celular a linha do cliente abre a ficha, sem a folha de resumo; o histórico de lá tem o roteiro próprio abaixo
  test.skip(!perfil(info).toque || perfil(info).celular);
  test.setTimeout(TEMPO.fluxo);
  const { editar, drawer } = await abrirEdicaoPeloDrawer(page, info);
  await page.goBack();
  await expect(page).toHaveURL(/\/cadastros\/clientes$/);
  await expect(drawer).toBeHidden();
  // o Voltar para na entrada da folha (mesma URL) e a folha desfaz essa entrada com um history.back() próprio; com a máquina carregada
  // ele chega depois de ~140 ms e um Avançar antes dele se perdia: só avança depois de a entrada da folha sair do histórico
  await expect.poll(() => page.evaluate(() => history.state?.nitrousLayer ?? null)).toBeNull();
  await page.goForward();
  await expect(page).toHaveURL(editar);
  await expect(page.getByTestId('nome')).toHaveValue('Cliente Histórico');
  await page.goForward();
  await expect(page).toHaveURL(editar);
  await expect(page.getByTestId('nome')).toHaveValue('Cliente Histórico');
});

// Raiz da falha que aparecia de vez em quando no teste acima (rodada 50556577807, perfil celular): o roteador só grava a rota de um
// Voltar depois de esperar os bloqueios (useBlocker da edição, ROB-21), e a folha decidia a direção do Avançar pelo índice que o
// roteador ainda tinha (o da edição), concluindo «voltar» e desfazendo o Avançar do usuário. Aqui o atraso é determinístico: um
// bloqueio que demora 600 ms deixa o roteador atrás do navegador; o Avançar logo depois do Voltar tem de chegar à edição.
test('toque: Avançar logo depois do Voltar chega à edição mesmo com o roteador atrasado', async ({ page }, info) => {
  // CEL-04: no celular a linha do cliente abre a ficha, sem a folha de resumo; o histórico de lá tem o roteiro próprio abaixo
  test.skip(!perfil(info).toque || perfil(info).celular);
  test.setTimeout(TEMPO.fluxo);
  const { editar, drawer } = await abrirEdicaoPeloDrawer(page, info);
  await page.evaluate(async () => {
    const { router } = await import(/* @vite-ignore */ '/src/router.tsx');
    const { history } = router as unknown as { history: { block(b: { blockerFn: () => Promise<boolean>; enableBeforeUnload: boolean }): () => void } };
    (window as unknown as { __soltarAtraso: () => void }).__soltarAtraso = history.block({
      blockerFn: () => new Promise<boolean>(r => setTimeout(() => r(false), 600)),
      enableBeforeUnload: false,
    });
  });
  await page.goBack();
  await expect(page).toHaveURL(/\/cadastros\/clientes$/);
  await expect(drawer).toBeHidden();
  await expect.poll(() => page.evaluate(() => history.state?.nitrousLayer ?? null)).toBeNull();
  await page.goForward(); // o roteador ainda está esperando o bloqueio do Voltar
  await expect(page).toHaveURL(editar);
  await page.evaluate(() => (window as unknown as { __soltarAtraso: () => void }).__soltarAtraso());
  await expect(page.getByTestId('nome')).toHaveValue('Cliente Histórico');
});

// Lote 49 (rodada 51055224179, tablets): com o Voltar antes de o arquivo da tela de edição chegar, a lista reaparecia com a folha ainda
// aberta, ela empilhava outra entrada e o Avançar sumia. Aqui o arquivo fica retido até depois do Voltar.
test('toque: Voltar antes de a edição carregar não apaga o Avançar', async ({ page }, info) => {
  // CEL-04: no celular a linha do cliente abre a ficha, sem a folha de resumo; o histórico de lá tem o roteiro próprio abaixo
  test.skip(!perfil(info).toque || perfil(info).celular);
  test.setTimeout(TEMPO.fluxo);
  let soltar = () => {};
  const solto = new Promise<void>(r => { soltar = r; });
  const { editar, drawer } = await abrirEdicaoPeloDrawer(page, info, async () => {
    await page.route(/\/pages\/cadastros\/PessoaForm\.tsx/, async rota => { await solto; await rota.continue(); });
  });
  await expect(drawer).toBeHidden(); // a lista saiu da tela; a edição ainda não chegou
  await expect(page.getByTestId('nome')).toHaveCount(0);
  await page.goBack();
  await expect(page).toHaveURL(/\/cadastros\/clientes$/);
  await expect(page.getByRole('link', { name: 'Cliente Histórico', exact: true })).toBeVisible(); // a lista voltou à tela
  await expect(drawer).toBeHidden();
  await expect.poll(() => page.evaluate(() => history.state?.nitrousLayer ?? null)).toBeNull();
  soltar();
  await page.goForward();
  await expect(page).toHaveURL(editar);
  await expect(page.getByTestId('nome')).toHaveValue('Cliente Histórico');
});


test('toque: fechar antes de nav preserva Voltar e Avançar em diferentes índices', async ({ page }, info) => {
  test.skip(!perfil(info).toque);
  await montar(page, `
    const h = R.createElement;
    return function Demo() {
      const [o, setO] = R.useState(false);
      return h(R.Fragment, null,
        h('button', { onClick: () => router.navigate({ to: '/cadastro' }) }, 'Rota anterior'),
        h('button', { onClick: () => setO(true) }, 'Abrir folha'),
        h(ui.Modal, { open: o, onClose: () => setO(false), title: 'Fechar e navegar' },
          h('button', { onClick: () => { flushSync(() => setO(false)); router.navigate({ to: '/cadastro' }); } }, 'Navegar depois de fechar')));
    };`);
  for (const preparar of [false, true]) {
    if (preparar) {
      await page.getByRole('button', { name: 'Rota anterior' }).click();
      await expect(page).toHaveURL(/\/cadastro$/);
      await page.evaluate(async () => {
        const { router } = await import(/* @vite-ignore */ '/src/router.tsx');
        await router.navigate({ to: '/login' });
      });
    }
    await page.getByRole('button', { name: 'Abrir folha', exact: true }).click();
    await page.getByRole('button', { name: 'Navegar depois de fechar' }).click();
    await expect(page).toHaveURL(/\/cadastro$/);
    await page.goBack();
    await expect(page).toHaveURL(/\/login$/);
    await expect.poll(() => page.evaluate(() => history.state?.nitrousLayer ?? null)).toBeNull();
    await page.goForward();
    await expect(page).toHaveURL(/\/cadastro$/);
    await page.goBack();
    await expect(page).toHaveURL(/\/login$/);
    // A entrada da folha tem o mesmo endereço: a URL já bate enquanto o 2º passo de volta ainda não chegou ao roteador,
    // e um clique nesse intervalo navega para a rota em que ele pensa estar (nada acontece). Espera a entrada real.
    await expect.poll(() => page.evaluate(() => history.state?.nitrousLayer ?? null)).toBeNull();
  }
});

test('toque: folha fechada pelo X não consome o Voltar após Avançar', async ({ page }, info) => {
  test.skip(!perfil(info).toque);
  await montar(page, DRAWER_E_PALETA);
  await page.evaluate(async () => {
    const { router } = await import(/* @vite-ignore */ '/src/router.tsx');
    await router.navigate({ to: '/cadastro' });
  });
  await expect(page).toHaveURL(/\/cadastro$/);
  await page.getByRole('button', { name: 'Abrir drawer' }).click();
  await page.getByRole('button', { name: 'Fechar resumo' }).click();
  await expect.poll(() => page.evaluate(() => history.state?.nitrousLayer ?? null)).toBeNull();
  await page.goForward();
  await expect.poll(() => page.evaluate(() => history.state?.nitrousLayer ?? null)).toBeNull();
  await page.goBack();
  await expect(page).toHaveURL(/\/login$/);
});

test('celular: Voltar e Avançar percorrem lista, ficha e edição sem prender o histórico', async ({ page }, info) => {
  test.skip(!perfil(info).celular);
  test.setTimeout(TEMPO.fluxo);
  await cadastrarEmpresa(page, 'Histórico da ficha', emailUnico('camadas', info), { nome: 'Admin Camadas' });
  await page.goto('/cadastros/clientes/novo?completo=1');
  await page.getByTestId('nome').fill('Cliente Histórico');
  await botaoSalvarCadastro(page).click();
  await expect(page.getByRole('heading', { level: 1 })).toContainText('Cliente Histórico');
  await page.goto('/cadastros/clientes');
  await page.getByRole('link', { name: /Cliente Histórico/ }).click();
  await expect(page).toHaveURL(/\/cadastros\/clientes\/[0-9a-f-]{36}$/);
  await page.getByRole('button', { name: 'Editar', exact: true }).click();
  await expect(page).toHaveURL(/\/editar$/);
  await expect(page.getByTestId('nome')).toHaveValue('Cliente Histórico');
  await page.goBack();
  await expect(page).toHaveURL(/\/cadastros\/clientes\/[0-9a-f-]{36}$/);
  await page.goBack();
  await expect(page).toHaveURL(/\/cadastros\/clientes$/);
  await page.goForward();
  await expect(page).toHaveURL(/\/cadastros\/clientes\/[0-9a-f-]{36}$/);
  await page.goForward();
  await expect(page).toHaveURL(/\/editar$/);
  await expect(page.getByTestId('nome')).toHaveValue('Cliente Histórico');
});
