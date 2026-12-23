#!/usr/bin/env node
// Guarda do ROB-56: formulário de rota com o que foi digitado e ainda não salvo usa `useSaidaSegura` (apps/web/src/lib/saida-segura.tsx),
// o aviso «Sair sem salvar?» do ROB-21. Reprova:
//  1. formulário da lista FORMULARIOS sem a chamada `useSaidaSegura(`;
//  2. arquivo que chama `const x = useSaidaSegura(` e não renderiza `{x.node}` (a pergunta nunca apareceria e o roteador só bloquearia).
// Formulário novo de rota entra na lista FORMULARIOS (e no spec e2e/tests/mobile-sair-sem-salvar.spec.ts).
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const RAIZ_PAGINAS = "apps/web/src/pages";
export const FORMULARIOS = [
  "cadastros/PessoaForm.tsx",
  "estoque/Compras.tsx",
  "financeiro/LancamentoForm.tsx",
  "itens/ItemForm.tsx",
  "vendas/Form.tsx",
  "fiscal/nfse/NotaServicoForm.tsx",
  "estoque/Cotacoes.tsx",
  "estoque/Transferencias.tsx",
  "estoque/Ajustes.tsx",
  "vendas/Devolucoes.tsx",
  "cadastros/Funcionarios.tsx",
  "CondicoesPagamento.tsx",
];

/** Problemas de um arquivo: [{ motivo }]. `obrigatorio` = o arquivo está na lista de formulários. */
export function analisar(fonte, obrigatorio = false) {
  const codigo = tira(fonte);
  const problemas = [];
  const chamadas = [...codigo.matchAll(/\b(?:const|let)\s+(\w+)\s*=\s*useSaidaSegura\(/g)];
  if (obrigatorio && !/\buseSaidaSegura\(/.test(codigo)) problemas.push({ motivo: "formulário de rota sem useSaidaSegura: o que foi digitado se perde ao sair sem aviso" });
  for (const [, nome] of chamadas) if (!new RegExp(`\\{\\s*${nome}\\.node\\s*\\}`).test(codigo)) problemas.push({ motivo: `useSaidaSegura em «${nome}» sem renderizar {${nome}.node}: a pergunta não aparece` });
  return problemas;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const erros = [];
  for (const arq of arquivosDe(join(raiz, RAIZ_PAGINAS), { excluir: /\.test\./ })) {
    const rel = arq.slice(join(raiz, RAIZ_PAGINAS).length + 1);
    for (const p of analisar(readFileSync(arq, "utf8"), FORMULARIOS.includes(rel))) erros.push(`${RAIZ_PAGINAS}/${rel}: ${p.motivo}`);
  }
  for (const f of FORMULARIOS) {
    try { readFileSync(join(raiz, RAIZ_PAGINAS, f)); } catch { erros.push(`${RAIZ_PAGINAS}/${f}: arquivo da lista FORMULARIOS não existe (renomeado? atualize scripts/check-saida-segura.mjs)`); }
  }
  if (erros.length) {
    console.error(`check-saida-segura: ${erros.length} problema(s)\n  ${erros.join("\n  ")}`);
    process.exit(1);
  }
  console.log(`check-saida-segura: ok (${FORMULARIOS.length} formulários de rota com saída segura)`);
}
