import { test, expect } from '@playwright/test';
import { verificaLayout } from './helpers/layout';
import { perfil } from './helpers/perfil';
import { hoje } from "./datas";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { emTodasAsLarguras } from "./helpers/layout";
import { usarServidorDeDesenvolvimento } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { acaoEmLote, selecionarNaLista } from "./helpers/pedido-celular";

test('Vendas usa as mesmas ações e seleção em todos os perfis', async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const email = emailUnico("cartoes", info);
  await cadastrarEmpresa(page, 'Teste cartões', email, { nome: 'Admin cartões' });
  const { get, post } = await apiLogada(page.request, email);
  const cliente = await post('/clientes', { tipo_pessoa: 'PF', nome: 'Cliente cartões' });
  const lojas = await get('/lojas');
  const produto = await post('/produtos', { nome: 'Produto cartões', lojas: [{ loja_id: lojas[0].id, atual: '10' }] });
  await post('/vendas', { cliente_id: cliente.id, data: hoje(), itens: [{ item_id: produto.id, quantidade: '1', valor_unit: '25,00' }], condicao: 'sem' });
  await page.goto('/vendas');
  await expect(page.getByText('Cliente cartões', { exact: true })).toBeVisible();
  const celular = perfil(info).celular;
  const lista = celular ? page.getByTestId('linha-venda') : page.locator('tbody tr');
  await expect(lista).toHaveCount(1);
  await expect(lista).toContainText('25,00');
  const toque = perfil(info).toque;
  if (celular) {
    await verificaLayout(page, { minimo: 44 });
    await expect(lista.getByRole('link')).toHaveAttribute('href', /\/vendas\/.+/);
    await page.getByRole('button', { name: 'Mais ações', exact: true }).click();
    await expect(page.getByRole('button', { name: 'Nova venda', exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Selecionar', exact: true })).toBeVisible();
    await page.keyboard.press('Escape');
    await selecionarNaLista(page, info);
    await lista.getByRole('checkbox').check();
    await expect(lista.getByRole('checkbox')).toBeChecked();
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('1 selecionada');
    await verificaLayout(page, { minimo: 44 });
  } else {
    if (toque) await verificaLayout(page, { navegacao: '.top, .gv, .lista-cartao .row-act button, .lista-cartao input' });
    await lista.getByRole('button', { name: /Ações do nº/ }).click();
    await expect(page.getByRole('link', { name: 'Ver venda', exact: true })).toBeVisible();
    await page.keyboard.press('Escape');
    await lista.getByRole('checkbox').check();
    await expect(lista).toHaveClass(/sel/);
    if (toque) await verificaLayout(page, { navegacao: '.top, .gv, .lista-cartao input' });
  }
});

test('Vendas: lote por toque e ação dentro da folha não abre o detalhe', async ({ page }, info) => {
  test.skip(!perfil(info).toque, 'fluxo de toque');
  test.setTimeout(TEMPO.fluxoLongo);
  const celular = perfil(info).celular;
  const email = emailUnico("lote", info);
  await cadastrarEmpresa(page, 'Teste lote', email, { nome: 'Admin lote' });
  const { get, post } = await apiLogada(page.request, email);
  const cliente = await post('/clientes', { tipo_pessoa: 'PF', nome: 'Cliente lote' });
  const lojas = await get('/lojas');
  const produto = await post('/produtos', { nome: 'Produto lote', lojas: [{ loja_id: lojas[0].id, atual: '10' }] });
  for (let i = 0; i < 3; i++) await post('/vendas', { cliente_id: cliente.id, data: hoje(), itens: [{ item_id: produto.id, quantidade: '1', valor_unit: '25,00' }], condicao: 'sem' });
  await page.goto('/vendas');
  const lista = celular ? page.getByTestId('linha-venda') : page.locator('tbody tr');
  await expect(lista).toHaveCount(3);

  if (celular) {
    // Ação dentro da folha (Informações da lista) não abre o detalhe da venda.
    await page.getByRole('button', { name: 'Mais ações', exact: true }).click();
    await page.getByRole('button', { name: 'Informações da lista', exact: true }).click();
    const folhaInfo = page.getByRole('dialog', { name: 'Informações da lista' });
    await folhaInfo.getByRole('button', { name: 'Loja', exact: true }).click();
    await page.keyboard.press('Escape');
    await expect(page).toHaveURL(/\/vendas$/);
    await expect(page.getByRole('dialog')).toHaveCount(0);

    // Lote: marcar 2, usar o rodapé da seleção e excluir.
    await selecionarNaLista(page, info);
    await expect(page.getByTestId('rodape-tarefa')).toContainText('Selecione uma venda');
    await lista.nth(0).getByRole('checkbox').check();
    await lista.nth(1).getByRole('checkbox').check();
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('2 selecionadas');
    await expect(page.getByTestId('rodape-tarefa')).toContainText('2 vendas');
    await acaoEmLote(page, info, 'lote-excluir', 'Excluir 2 selecionados');
    await page.getByRole('button', { name: 'Excluir', exact: true }).click();
    await expect(lista).toHaveCount(1);
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Vendas');
  } else {
    // Alterar a situação dentro da folha de ações não abre o detalhe.
    await lista.first().getByRole('button', { name: /Ações do nº/ }).click();
    const select = page.getByRole('dialog').getByRole('combobox').first();
    const atual = await select.inputValue();
    const outra = await select.locator('option').evaluateAll((os, a) => (os as HTMLOptionElement[]).find(o => o.value !== a)!.value, atual);
    await select.selectOption(outra);
    await expect(page.getByText(/^Situação: /)).toBeVisible();
    await expect(page).toHaveURL(/\/vendas$/);
    await expect(page.getByRole('dialog')).toHaveCount(0);

    // Lote: marcar 2, usar a barra e excluir.
    await lista.nth(0).getByRole('checkbox').check();
    await lista.nth(1).getByRole('checkbox').check();
    await page.getByRole('button', { name: /Mais ações \(2\)/ }).click();
    await page.getByRole('dialog').getByRole('button', { name: /Excluir 2 selecionado/ }).click();
    await page.getByRole('button', { name: 'Excluir', exact: true }).click();
    await expect(lista).toHaveCount(1);
  }
});

test.describe("dev", () => {
  usarServidorDeDesenvolvimento(test); // I-19: importa /src/... (só no Vite dev)
test('tabela responsiva preserva conteúdo, ações e seleção', async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  await page.routeWebSocket('**', ws => ws.close());
  await page.goto('/login');
  await page.evaluate(async () => {
    const load = (url: string) => import(/* @vite-ignore */ url);
    const main = await (await fetch('/src/main.tsx')).text();
    const react = await load(main.match(/from "([^"]*\/react\.js[^"]*)"/)![1]);
    const R = react.default ?? react;
    const client = await load(main.match(/from "([^"]*react-dom_client\.js[^"]*)"/)![1]);
    const { TabelaResponsiva } = await load('/src/ui/ListaCartoes.tsx');
    const { Popover } = await load('/src/ui/ui.tsx');
    const h = R.createElement;
    function Demo() {
      const [sel, setSel] = R.useState([] as number[]);
      const [resultado, setResultado] = R.useState('');
      const cols = [
        { id: 'sel', label: '', prioridade: 1, papel: 'selecao' },
        ...['Número', 'Cliente', 'Situação', 'Valor', 'Secundário'].map((label, i) => ({ id: label, label, prioridade: i === 4 ? 3 : 1 })),
        { id: 'acoes', label: '', prioridade: 1, papel: 'acoes' },
      ];
      return h('main', { id: 'demo' }, h('output', null, resultado),
        sel.length > 0 && h('button', { onClick: () => setResultado(`${sel.length} em lote`) }, 'Executar lote'),
        h(TabelaResponsiva, { colunas: cols, className: 'table-wrap' }, h('table', null,
          h('thead', null, h('tr', null, cols.map(c => h('th', { key: c.id }, c.label)))),
          h('tbody', null, Array.from({ length: 31 }, (_, i) => h('tr', { key: i, onClick: (e: MouseEvent) => { if (!(e.target as HTMLElement).closest('input,button,a')) setResultado(`Detalhe ${i}`); } },
            h('td', null, h('input', { type: 'checkbox', 'aria-label': `Selecionar ${i}`, checked: sel.includes(i), onChange: () => setSel(sel.includes(i) ? sel.filter((n: number) => n !== i) : [...sel, i]) })),
            ...[String(i), `Cliente ${i}`, 'Em aberto', 'R$ 25,00', 'Secundário'].map((v, j) => h('td', { key: j }, h('span', null, v))),
            h('td', null, h('div', { className: 'row-act' }, h(Popover, { trigger: ({ toggle, ref }: any) => h('button', { ref, onClick: toggle, 'aria-label': `Ações ${i}` }, '⋯') }, (close: () => void) => h('button', { onClick: close }, 'Ver registro'))))))))));
    }
    document.getElementById('root')?.remove();
    const host = document.createElement('div'); document.body.append(host);
    (client.default ?? client).createRoot(host).render(h(Demo));
  });
  const celular = perfil(info).celular;
  await expect(page.getByText('Cliente 0', { exact: true })).toBeVisible();
  await expect(page.getByText('R$ 25,00', { exact: true }).first()).toBeVisible();
  if (celular) {
    await expect(page.locator('.lista-cartao')).toHaveCount(30);
    await page.getByRole('button', { name: 'Carregar mais' }).click();
    await expect(page.locator('.lista-cartao')).toHaveCount(31);
    await page.getByRole('button', { name: 'Selecionar', exact: true }).click();
  } else {
    await expect(page.locator('tbody tr')).toHaveCount(31);
    await expect(page.getByRole('columnheader', { name: 'Secundário' })).toHaveCount(perfil(info).toque ? 0 : 1);
  }
  await page.getByLabel('Selecionar 0', { exact: true }).check();
  await page.getByLabel('Selecionar 1', { exact: true }).check();
  await page.getByRole('button', { name: 'Executar lote' }).click();
  await expect(page.locator('output')).toHaveText('2 em lote');
  await page.getByRole('button', { name: 'Ações 0', exact: true }).click();
  await expect(page.getByRole('button', { name: 'Ver registro' })).toBeVisible();
  await page.keyboard.press('Escape');
  await emTodasAsLarguras(page, async ({ width, tema: theme }) => {
    expect(await page.locator('#demo').evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
    await page.screenshot({ path: info.outputPath(`lista-${width}-${theme}.png`) });
  }, { larguras: perfil(info).larguras });
});
});
