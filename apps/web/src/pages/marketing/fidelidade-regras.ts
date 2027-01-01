// Regras compartilhadas de Fidelidade (computador/tablet e celular, CEL-16B): regras por loja e resgate em vale.
import type { Schemas } from "@nitrous/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useAcaoUnicaDaTela, useEstadoDaTela, useIntencoesDaTela } from "../../lib/estado-da-tela";
import { brl } from "../../lib/format";
import { cabecalhoIdempotencia } from "../../lib/idempotencia";
import { api, useCan } from "../../lib/session";
import { useConfirm, useToast } from "../../ui/ui";

export type ConfigFidelidade = Schemas["FidelidadeConfigLoja"];

const num = (s: string, padrao: number) => (Number.isFinite(parseInt(s, 10)) ? parseInt(s, 10) : padrao);

/** Muda quando o servidor traz outro valor: o rascunho recomeça dele. */
export const chaveDaConfig = (c: ConfigFidelidade) =>
  `${c.loja_id}-${c.ativo}-${c.pontos_por_real}-${c.pontos_resgate}-${c.valor_resgate}-${c.validade_meses}-${c.avisar_dias}`;

export function useFidelidade() {
  const pode = useCan();
  // erro-silencioso: quem mostra o erro são as telas de Fidelidade (computador e celular)
  const q = useQuery({ queryKey: ["fidelidade", "config"], queryFn: () => api.call(api.client.GET("/fidelidade/config")) });
  return { pode, q, falhou: q.isError };
}

export function useConfigLoja(inicial: ConfigFidelidade, { celular = false }: { celular?: boolean } = {}) {
  const toast = useToast();
  const qc = useQueryClient();
  const [c, setC] = useEstadoDaTela(`fid:cfg:${chaveDaConfig(inicial)}`, () => ({
    ...inicial,
    pontos_resgate: String(inicial.pontos_resgate),
    validade_meses: String(inicial.validade_meses),
    avisar_dias: String(inicial.avisar_dias),
  }));
  const mut = useMutation({
    networkMode: celular ? "always" : "online",
    mutationFn: () =>
      api.call(
        api.client.PUT("/fidelidade/config/{loja_id}", {
          params: { path: { loja_id: inicial.loja_id } },
          body: { ativo: c.ativo, pontos_por_real: c.pontos_por_real, pontos_resgate: num(c.pontos_resgate, 100), valor_resgate: c.valor_resgate, validade_meses: num(c.validade_meses, 12), avisar_dias: num(c.avisar_dias, 30) },
        }),
      ),
    onSuccess: () => {
      toast("Regras de pontos salvas.", "ok");
      void qc.invalidateQueries({ queryKey: ["fidelidade", "config"] });
    },
    onError: (e) => toast(e.message, "erro"),
  });
  const acao = useAcaoUnicaDaTela(`fid:salvar:${inicial.loja_id}`, async () => {
    await mut.mutateAsync().catch(() => undefined); // melhor-esforço: o aviso sai no onError
  });
  const set = (k: keyof typeof c, v: string | boolean) => setC((x) => ({ ...x, [k]: v }));
  const { confirm, node: confirmNode } = useConfirm();

  /** No celular, ligar, desligar ou mudar regras em vigor só vale depois de confirmado. */
  const salvar = async () => {
    const ligaOuDesliga = c.ativo !== inicial.ativo;
    const mudouEmVigor =
      inicial.ativo &&
      (Number(c.pontos_por_real) !== Number(inicial.pontos_por_real) ||
        Number(c.valor_resgate) !== Number(inicial.valor_resgate) ||
        num(c.pontos_resgate, 100) !== inicial.pontos_resgate ||
        num(c.validade_meses, 12) !== inicial.validade_meses ||
        num(c.avisar_dias, 30) !== inicial.avisar_dias);
    if (celular && (ligaOuDesliga || mudouEmVigor)) {
      const titulo = !ligaOuDesliga ? "Alterar as regras em vigor?" : c.ativo ? "Ativar o programa de pontos?" : "Desativar o programa de pontos?";
      const botao = !ligaOuDesliga ? "Alterar regras" : c.ativo ? "Ativar programa" : "Desativar programa";
      const dias = num(c.avisar_dias, 30);
      const aviso =
        c.ativo && dias > 0 && num(c.validade_meses, 12) > 0
          ? ` O aviso de vencimento vai por e-mail, ${dias} ${dias === 1 ? "dia" : "dias"} antes, aos clientes com consentimento.`
          : "";
      const ok = await confirm(titulo, `Vale para todos os clientes identificados nas vendas da loja ${inicial.loja_nome}.${aviso}`, botao, ligaOuDesliga && !c.ativo, "Cancelar", true);
      if (!ok) return;
    }
    await acao.executar();
  };

  return { c, set, salvar, salvando: acao.ocupado, confirmNode };
}

export function useResgate(configs: ConfigFidelidade[], { celular = false }: { celular?: boolean } = {}) {
  const pode = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const { confirm, node: confirmNode } = useConfirm();
  const [cliente, setCliente] = useEstadoDaTela<{ id: string; nome: string } | null>("fid:cliente", null);
  const [loja, setLoja] = useEstadoDaTela("fid:loja-resgate", configs[0]?.loja_id ?? "");
  const [blocos, setBlocos] = useEstadoDaTela("fid:blocos", "1");
  const intencaoDe = useIntencoesDaTela("fid:resgate");
  const cfg = configs.find((c) => c.loja_id === loja) ?? configs[0];
  const n = Math.max(1, num(blocos, 1));
  const pontos = cfg ? n * cfg.pontos_resgate : 0;
  const valor = cfg ? brl(Number(cfg.valor_resgate) * n) : "";

  const mut = useMutation({
    networkMode: celular ? "always" : "online",
    mutationFn: () => {
      const id = cliente!.id;
      const body = { loja_id: cfg.loja_id, pontos };
      // uma chave por cliente: a resposta perdida, tentada de novo, devolve o mesmo vale
      return intencaoDe(id)(body, (chave) => api.call(api.client.POST("/clientes/{id}/fidelidade/resgatar", { params: { path: { id }, header: cabecalhoIdempotencia(chave) }, body })));
    },
    onSuccess: (r) => {
      toast(`Vale ${r.vale_codigo} de ${brl(r.valor)} gerado.`, "ok");
    },
    onError: (e) => toast(e.message, "erro"),
    // também no erro: a resposta pode ter se perdido depois de o vale existir, e o extrato mostra o saldo do servidor
    onSettled: () => void qc.invalidateQueries({ queryKey: ["fidelidade", "extrato"] }),
  });
  const acao = useAcaoUnicaDaTela(`fid:resgatar:${cliente?.id ?? ""}`, async () => {
    await mut.mutateAsync().catch(() => undefined); // melhor-esforço: o aviso sai no onError
  });

  /** No celular o vale só sai depois de confirmado. */
  const resgatar = async () => {
    if (celular && !(await confirm("Gerar o vale-compra?", `${cliente!.nome} troca ${pontos} pontos por um vale de ${valor}.`, "Gerar vale", false, "Cancelar", true))) return;
    await acao.executar();
  };

  return { pode, cliente, setCliente, loja, setLoja, blocos, setBlocos, cfg, pontos, valor, resgatar, resgatando: acao.ocupado, confirmNode };
}
