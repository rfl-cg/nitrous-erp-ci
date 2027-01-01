// Regras e ganchos compartilhados de crédito do cliente (computador, tablet e celular).
import type { Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { msgErro } from "../../lib/erro";
import { useAcaoUnicaDaTela, useEstadoDaTela, useIntencaoDaTela } from "../../lib/estado-da-tela";
import { brl } from "../../lib/format";
import { cabecalhoIdempotencia } from "../../lib/idempotencia";
import { RAIZ_CAMADA, useIrParaErro } from "../../lib/ir-para-erro";
import { n2, parseNum } from "../../lib/numeros";
import { api, useCan, useMe } from "../../lib/session";
import { useCodigoGerente } from "../../ui/CodigoGerenteModal";
import { useConfirm, useToast } from "../../ui/ui";
import { errosDe, hoje, useFinContas, useFinFormas, type EntidadeSel } from "./comum";
import { useCampoDaTela, useErrosDaTela } from "./formulario-da-tela";

export const ROTULO_CREDITO: Record<string, string> = {
  estorno_devolucao: "Devolução desfeita",
  adiantamento: "Adiantamento",
  excedente: "Excedente",
  uso: "Pagou conta a receber",
  estorno_uso: "Baixa estornada",
  cancelamento: "Crédito cancelado",
  devolucao: "Devolvido em dinheiro",
};

export function useCreditoCliente(protegido = false) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [cliente, setCliente] = useEstadoDaTela<EntidadeSel | null>("fin-credito:cliente", null);
  const [novo, setNovo] = useEstadoDaTela("fin-credito:novo", false);
  const [devolver, setDevolver] = useEstadoDaTela<Schemas["CreditoCliente"] | null>("fin-credito:devolver", null);

  // erro-silencioso: devolvida ao chamador; exibida no CorpoDaLista
  const lista = useQuery({
    queryKey: ["fin-creditos"],
    queryFn: () => api.call(api.client.GET("/financeiro/creditos-cliente", { params: { query: { com_saldo: true } } })),
  });
  // erro-silencioso: devolvida ao chamador; exibida no CorpoDaLista
  const extrato = useQuery({
    enabled: !!cliente,
    queryKey: ["fin-credito-extrato", cliente?.id],
    queryFn: () => api.call(api.client.GET("/financeiro/clientes/{id}/credito", { params: { path: { id: cliente!.id } } })),
    networkMode: "always",
  });
  const semRedeLista = !lista.data && lista.isPaused && !lista.isError;
  const semRedeExtrato = !extrato.data && extrato.isPaused && !extrato.isError;

  const recarregar = () => {
    qc.invalidateQueries({ queryKey: ["fin-creditos"] });
    qc.invalidateQueries({ queryKey: ["fin-credito-extrato"] });
    qc.invalidateQueries({ queryKey: ["fin-contas"] });
    qc.invalidateQueries({ queryKey: ["receber"] }); // chave-dinamica: [tipo, "lista", …] em financeiro/Lancamentos.tsx
  };

  const enviarCancelar = useAcaoUnicaDaTela("fin-credito:cancelar", async (c: Schemas["CreditoCliente"]) => {
    try {
      await api.call(api.client.POST("/financeiro/creditos-cliente/{id}/cancelar", { params: { path: { id: c.id } } }));
      toast("Crédito cancelado");
      recarregar();
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  });

  const cancelar = async (c: Schemas["CreditoCliente"]) => {
    if (enviarCancelar.ocupado) return;
    const ok = await confirm(
      "Cancelar o crédito?",
      `O recebimento de ${brl(c.valor)} será estornado e o crédito será removido. Disponível apenas para crédito não utilizado.`,
      "Cancelar crédito",
      true,
      "Cancelar",
      protegido,
    );
    if (!ok) return;
    await enviarCancelar.executar(c);
  };

  const enviarDesfazer = useAcaoUnicaDaTela("fin-credito:desfazer", async (devolucaoId: string, c: Schemas["CreditoCliente"]) => {
    try {
      await api.call(api.client.POST("/financeiro/creditos-cliente/{id}/devolucoes/{devolucao_id}/desfazer", { params: { path: { id: c.id, devolucao_id: devolucaoId } } }));
      toast("Devolução desfeita");
      recarregar();
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  });

  const desfazer = async (devolucaoId: string, c: Schemas["CreditoCliente"]) => {
    if (enviarDesfazer.ocupado) return;
    const ok = await confirm(
      "Desfazer a devolução?",
      "A saída de dinheiro é estornada e o valor retorna ao saldo do crédito. Indisponível se a saída já foi conciliada com o extrato ou se o período está fechado.",
      "Desfazer devolução",
      true,
      "Cancelar",
      protegido,
    );
    if (!ok) return;
    await enviarDesfazer.executar(devolucaoId, c);
  };

  return {
    can,
    cliente,
    setCliente,
    novo,
    setNovo,
    devolver,
    setDevolver,
    lista,
    extrato,
    recarregar,
    cancelar,
    cancelando: enviarCancelar.ocupado,
    desfazer,
    desfazendo: enviarDesfazer.ocupado,
    podeNovo: can("financeiro.receber.criar") && can("financeiro.baixar"),
    clientes: lista.data?.clientes ?? [],
    semRedeLista,
    semRedeExtrato,
    confirmNode: node,
  };
}

export function useDevolverCredito(credito: Schemas["CreditoCliente"], onDone: () => void, onClose: () => void) {
  const toast = useToast();
  // erro-silencioso: devolvida ao chamador; exibida no ErroApoio
  const contas = useFinContas();
  const chave = `fin-credito:form-devolver:${credito.id}`;
  const [f, setF, limparF, sujo] = useCampoDaTela(chave, () => ({ valor: n2(parseNum(credito.saldo)), data: hoje(), conta: "", obs: "" }));
  const [erros, setErros, limparErros] = useErrosDaTela(chave);
  const intencao = useIntencaoDaTela(`fin-credito-devolver:${credito.id}`);
  const limpar = () => {
    limparF();
    limparErros();
    intencao.limpar();
  };
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const set = (k: keyof typeof f, v: string) => setF((x) => ({ ...x, [k]: v }));
  const { comGerente, node: gerenteNode } = useCodigoGerente();

  const enviar = useAcaoUnicaDaTela(`fin-credito-devolver:${credito.id}`, async (codigo_gerente?: string) => {
    const body: Schemas["DevolucaoCreditoInput"] = { valor: f.valor, data: f.data, conta_bancaria_id: f.conta || undefined, observacao: f.obs || undefined };
    await intencao({ id: credito.id, body }, (chave) =>
      api.call(api.client.POST("/financeiro/creditos-cliente/{id}/devolver", { params: { path: { id: credito.id }, header: cabecalhoIdempotencia(chave) }, body: { ...body, codigo_gerente } })),
    );
    toast("Adiantamento devolvido: o valor foi debitado da conta e o saldo do crédito diminuiu");
    limpar();
    onDone();
  });

  const executar = async () => {
    if (enviar.ocupado) return;
    setErros({});
    try {
      await comGerente(async (codigo_gerente) => {
        await enviar.executar(codigo_gerente);
        return true;
      });
    } catch (e) {
      setErros(errosDe(e));
      irParaErro();
    }
  };
  return { contas, f, set, erros, executar, ocupado: enviar.ocupado, gerenteNode, sujo, fechar: () => (limpar(), onClose()) };
}

export function useAdiantamentoClienteForm(inicial: EntidadeSel | null, onDone: (c: EntidadeSel) => void, onClose: () => void) {
  const toast = useToast();
  const me = useMe();
  // erro-silencioso: devolvida ao chamador; exibida no ErroApoio
  const contas = useFinContas();
  // erro-silencioso: devolvida ao chamador; exibida no ErroApoio
  const formas = useFinFormas();
  const chave = "fin-credito:form-novo";
  const [cli, setCli, limparCli, outroCliente] = useCampoDaTela<EntidadeSel | null>(`${chave}:cliente`, () => inicial);
  const [f, setF, limparF, sujo] = useCampoDaTela(chave, () => ({ valor: "", data: hoje(), conta: "", forma: "", obs: "" }));
  const [erros, setErros, limparErros] = useErrosDaTela(chave);
  const intencao = useIntencaoDaTela("fin-credito:novo");
  const limpar = () => {
    limparCli();
    limparF();
    limparErros();
    intencao.limpar();
  };
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const set = (k: keyof typeof f, v: string) => setF((x) => ({ ...x, [k]: v }));
  const lojaId = me.data?.loja_atual?.id;

  const { executar, ocupado } = useAcaoUnicaDaTela("fin-credito:novo", async () => {
    setErros({});
    if (!cli) {
      setErros({ cliente_id: "Selecione o cliente." });
      irParaErro();
      return;
    }
    const body: Schemas["AdiantamentoClienteInput"] = {
      cliente_id: cli.id,
      valor: f.valor,
      data: f.data,
      conta_bancaria_id: f.conta || undefined,
      forma_pagamento_id: f.forma || undefined,
      observacao: f.obs || undefined,
    };
    try {
      await intencao(body, (chave) =>
        api.call(api.client.POST("/financeiro/creditos-cliente", { params: { header: cabecalhoIdempotencia(chave) }, body })),
      );
      toast(`Adiantamento de ${brl(parseNum(f.valor))} registrado: o valor foi convertido em crédito de ${cli.nome}`);
      limpar();
      onDone(cli);
    } catch (e) {
      setErros(errosDe(e));
      irParaErro();
    }
  });
  return { contas, formas, cli, setCli, f, set, erros, lojaId, executar, ocupado, sujo: sujo || outroCliente, fechar: () => (limpar(), onClose()) };
}
