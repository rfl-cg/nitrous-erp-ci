// Regras e ganchos compartilhados dos cheques recebidos (computador, tablet e celular).
import { ehProblema, type Schemas } from "@nitrous/api-client";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { useSearch } from "@tanstack/react-router";
import { useDebouncedValor, usePaginaQueReinicia } from "../../lib/debounce";
import { msgErro } from "../../lib/erro";
import { useAcaoUnicaDaTela, useEstadoDaTela, useReiniciarNaTela } from "../../lib/estado-da-tela";
import { brl } from "../../lib/format";
import { useRegistrosPorPagina } from "../../lib/gerais";
import { RAIZ_CAMADA, useIrParaErro } from "../../lib/ir-para-erro";
import { parseNum } from "../../lib/numeros";
import { api, useCan } from "../../lib/session";
import type { Tom } from "../../ui/celular/Linha";
import { useCodigoGerente } from "../../ui/CodigoGerenteModal";
import { useConfirm, useToast } from "../../ui/ui";
import { errosDe, hoje, naMaquininha, useFinContas } from "./comum";
import { useCampoDaTela, useErrosDaTela } from "./formulario-da-tela";

export type Cheque = Schemas["ChequeRecebido"];

export const SITUACAO_CHEQUE: Record<string, { rotulo: string; cor: string; tom: Tom }> = {
  em_carteira: { rotulo: "Em carteira", cor: "azul", tom: "info" },
  depositado: { rotulo: "Depositado", cor: "amarelo", tom: "aviso" },
  compensado: { rotulo: "Compensado", cor: "verde", tom: "sucesso" },
  devolvido: { rotulo: "Devolvido", cor: "vermelho", tom: "perigo" },
  repassado: { rotulo: "Repassado", cor: "roxo", tom: "neutro" },
};

export const ANTECIPADO = "cheque_antes_do_bom_para";
export const ehAntecipado = (e: unknown) => ehProblema(e, ANTECIPADO);

export function useCheques(protegido = false) {
  const registrosPorPagina = useRegistrosPorPagina();
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const busca0 = useSearch({ strict: false }) as { de?: string; ate?: string; cheque?: string };
  const [visao, setVisao] = useEstadoDaTela<"lista" | "carteira">("fin-cheques:visao", "lista");
  const [q, setQ] = useEstadoDaTela("fin-cheques:q", "");
  const busca = useDebouncedValor(q, 250);
  const [situacao, setSituacao] = useEstadoDaTela("fin-cheques:situacao", "");
  const [de, setDe] = useEstadoDaTela("fin-cheques:de", busca0.de ?? "");
  const [ate, setAte] = useEstadoDaTela("fin-cheques:ate", busca0.ate ?? "");
  const [page, setPage] = usePaginaQueReinicia(busca);
  const [novo, setNovo] = useEstadoDaTela("fin-cheques:novo", false);
  const [depositar, setDepositar] = useEstadoDaTela<Cheque | null>("fin-cheques:depositar", null);
  const [devolver, setDevolver] = useEstadoDaTela<Cheque | null>("fin-cheques:devolver", null);
  const [repassar, setRepassar] = useEstadoDaTela<Cheque | null>("fin-cheques:repassar", null);

  // O filtro do endereço vale quando o endereço muda, não a cada troca de vista: senão ele voltaria por cima do que a pessoa escolheu.
  useReiniciarNaTela("fin-cheques:url", [busca0.de, busca0.ate, busca0.cheque], () => {
    if (busca0.cheque) setSituacao("");
    if (busca0.de !== undefined) {
      setDe(busca0.de);
      setPage(1);
    }
    if (busca0.ate !== undefined) {
      setAte(busca0.ate);
      setPage(1);
    }
  });

  // erro-silencioso: devolvida ao chamador; exibida em CorpoDaLista
  const lista = useQuery({
    queryKey: ["cheques", "lista", busca, situacao, de, ate, page, registrosPorPagina],
    queryFn: () =>
      api.call(
        api.client.GET("/financeiro/cheques", {
          params: { query: { q: busca || undefined, status: (situacao || undefined) as never, de: de || undefined, ate: ate || undefined, page, per_page: registrosPorPagina } },
        }),
      ),
    placeholderData: keepPreviousData,
    enabled: visao === "lista",
  });
  // erro-silencioso: devolvida ao chamador; exibida em ErroCarregar/ListaCelular
  const carteira = useQuery({
    queryKey: ["cheques", "carteira"],
    queryFn: () => api.call(api.client.GET("/financeiro/cheques/carteira", { params: { query: {} } })),
    enabled: visao === "carteira",
  });
  const itens = lista.data?.items ?? [];

  const recarregar = () => {
    qc.invalidateQueries({ queryKey: ["cheques"] });
    qc.invalidateQueries({ queryKey: ["receber"] }); // chave-dinamica: [tipo, "lista", …] em financeiro/Lancamentos.tsx
    qc.invalidateQueries({ queryKey: ["pagar"] }); // chave-dinamica: [tipo, "lista", …] em financeiro/Lancamentos.tsx
  };

  const filtrando = !!(busca || de || ate);
  const limpar = () => {
    setQ("");
    setSituacao("");
    setDe("");
    setAte("");
    setPage(1);
  };

  const enviarCompensar = useAcaoUnicaDaTela("fin-cheques:compensar", async (c: Cheque, confirmar: boolean, aoConcluir?: () => void): Promise<void> => {
    await api.call(api.client.POST("/financeiro/cheques/{id}/compensar", { params: { path: { id: c.id } }, body: { confirmar_cobranca_na_maquininha: confirmar || undefined } }));
    toast("Cheque compensado: a parcela foi baixada");
    recarregar();
    aoConcluir?.();
  });

  const compensar = async (c: Cheque, aoConcluir?: () => void): Promise<void> => {
    if (enviarCompensar.ocupado) return;
    const ok = await confirm(
      `Compensar o cheque nº ${c.numero}?`,
      `A parcela nº ${c.lancamento_numero} será baixada em ${brl(c.valor)} na conta ${c.conta_financeira_nome || "do depósito"}.`,
      "Compensar",
      false,
      "Cancelar",
      protegido,
    );
    if (!ok) return;
    try {
      await naMaquininha(confirm, async (confirmar) => {
        await enviarCompensar.executar(c, confirmar, aoConcluir);
        return true;
      });
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  };

  const enviarReapresentar = useAcaoUnicaDaTela("fin-cheques:reapresentar", async (c: Cheque, aoConcluir?: () => void): Promise<void> => {
    try {
      await api.call(api.client.POST("/financeiro/cheques/{id}/reapresentar", { params: { path: { id: c.id } } }));
      toast("Cheque retornado à carteira");
      recarregar();
      aoConcluir?.();
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  });

  const reapresentar = async (c: Cheque, aoConcluir?: () => void): Promise<void> => {
    if (enviarReapresentar.ocupado) return;
    const ok = await confirm(
      `Reapresentar o cheque nº ${c.numero}?`,
      "O cheque retorna à carteira e pode ser depositado novamente. A devolução fica no histórico. Disponível apenas após a primeira devolução.",
      "Reapresentar",
      false,
      "Cancelar",
      protegido,
    );
    if (!ok) return;
    await enviarReapresentar.executar(c, aoConcluir);
  };

  const enviarExcluir = useAcaoUnicaDaTela("fin-cheques:excluir", async (c: Cheque, aoConcluir?: () => void): Promise<void> => {
    try {
      await api.call(api.client.DELETE("/financeiro/cheques/{id}", { params: { path: { id: c.id } } }));
      toast("Cheque excluído");
      recarregar();
      aoConcluir?.();
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  });

  const excluir = async (c: Cheque, aoConcluir?: () => void): Promise<void> => {
    if (enviarExcluir.ocupado) return;
    const ok = await confirm(
      `Excluir o cheque nº ${c.numero}?`,
      "O cheque ainda está na carteira e não alterou nenhuma parcela.",
      "Excluir",
      true,
      "Cancelar",
      protegido,
    );
    if (!ok) return;
    await enviarExcluir.executar(c, aoConcluir);
  };

  const semRedeLista = !lista.data && lista.isPaused && !lista.isError;
  const semRedeCarteira = !carteira.data && carteira.isPaused && !carteira.isError;

  return {
    can,
    registrosPorPagina,
    busca0,
    visao,
    setVisao,
    q,
    setQ,
    busca,
    situacao,
    setSituacao,
    de,
    setDe,
    ate,
    setAte,
    page,
    setPage,
    novo,
    setNovo,
    depositar,
    setDepositar,
    devolver,
    setDevolver,
    repassar,
    setRepassar,
    lista,
    carteira,
    itens,
    recarregar,
    filtrando,
    limpar,
    compensar,
    compensando: enviarCompensar.ocupado,
    reapresentar,
    reapresentando: enviarReapresentar.ocupado,
    excluir,
    excluindo: enviarExcluir.ocupado,
    resumo: lista.data?.resumo ?? [],
    vazioTotal: !lista.isLoading && itens.length === 0 && !filtrando && !situacao,
    semRedeLista,
    semRedeCarteira,
    confirmNode: node,
  };
}

export function useNovoCheque(onDone: () => void, onClose: () => void) {
  const toast = useToast();
  const chave = "fin-cheques:form-novo";
  const [cliente, setCliente, limparCliente, comCliente] = useCampoDaTela<{ id: string; nome: string } | null>(`${chave}:cliente`, () => null);
  const [parcela, setParcela, limparParcela, comParcela] = useCampoDaTela(`${chave}:parcela`, () => "");
  const [f, setF, limparF, comCampos] = useCampoDaTela(chave, () => ({ numero: "", banco: "", agencia: "", conta: "", emitente: "", valor: "", bom_para: "" }));
  const [erros, setErros, limparErros] = useErrosDaTela(chave);
  const limpar = () => {
    limparCliente();
    limparParcela();
    limparF();
    limparErros();
  };
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  // erro-silencioso: o placeholder do select avisa quando a consulta falha
  const parcelas = useQuery({
    queryKey: ["cheques", "parcelas", cliente?.id],
    queryFn: () => api.call(api.client.GET("/financeiro/contas-a-receber", { params: { query: { pessoa_id: cliente!.id, loja_id: "todas", per_page: 100 } } })),
    enabled: !!cliente,
    networkMode: "always",
  });
  const abertas = (parcelas.data?.items ?? []).filter((l) => l.status !== "cancelado" && Number(l.saldo) > 0);
  const escolhida = abertas.find((l) => l.id === parcela);
  const set = (k: keyof typeof f, v: string) => setF((x) => ({ ...x, [k]: v }));

  const salvar = async () => {
    const e: Record<string, string> = {};
    if (!cliente) e.cliente_id = "Selecione o cliente.";
    if (!parcela) e.lancamento_id = "Selecione a parcela paga pelo cheque.";
    if (!f.numero.trim()) e.numero = "Informe o número.";
    if (!f.banco.trim()) e.banco = "Informe o banco.";
    if (!f.emitente.trim()) e.emitente = "Informe o emitente.";
    if (!(parseNum(f.valor) > 0)) e.valor = "Informe o valor.";
    if (!f.bom_para) e.bom_para = "Informe o «bom para».";
    setErros(e);
    if (Object.keys(e).length) return irParaErro();
    try {
      await api.call(
        api.client.POST("/financeiro/cheques", {
          body: {
            cliente_id: cliente!.id,
            lancamento_id: parcela,
            numero: f.numero.trim(),
            banco: f.banco.trim(),
            agencia: f.agencia.trim(),
            conta: f.conta.trim(),
            emitente: f.emitente.trim(),
            valor: String(parseNum(f.valor)),
            bom_para: f.bom_para,
          },
        }),
      );
      toast("Cheque registrado na carteira");
      limpar();
      onDone();
    } catch (err) {
      const campos = errosDe(err);
      setErros(campos);
      if (campos._) toast(msgErro(err), "erro");
      else irParaErro();
    }
  };
  const { executar, ocupado } = useAcaoUnicaDaTela("fin-cheques:novo", salvar);

  const sujo = comCliente || comParcela || comCampos;
  return { cliente, setCliente, parcela, setParcela, f, set, erros, parcelas, abertas, escolhida, salvar: executar, salvando: ocupado, sujo, fechar: () => (limpar(), onClose()) };
}

export function useDepositarCheque(cheque: Cheque, onDone: () => void, onClose: () => void, protegido = false) {
  const toast = useToast();
  const { confirm, node } = useConfirm();
  // erro-silencioso: devolvida ao chamador; exibida no ErroApoio
  const contas = useFinContas();
  const chave = `fin-cheques:form-depositar:${cheque.id}`;
  const [conta, setConta, limparConta, comConta] = useCampoDaTela(`${chave}:conta`, () => "");
  const [data, setData, limparData, outraData] = useCampoDaTela(`${chave}:data`, hoje);
  const [erro, setErro, limparErro] = useCampoDaTela(`${chave}:erro`, () => "");
  const limpar = () => {
    limparConta();
    limparData();
    limparErro();
  };

  const enviar = useAcaoUnicaDaTela(`fin-cheques:depositar:${cheque.id}`, async (confirmar: boolean) => {
    await api.call(
      api.client.POST("/financeiro/cheques/{id}/depositar", {
        params: { path: { id: cheque.id } },
        body: { conta_bancaria_id: conta, data, confirmar_antecipado: confirmar },
      }),
    );
    toast("Cheque depositado. A parcela é baixada na compensação.");
    limpar();
    onDone();
  });

  const depositar = async (confirmar = false): Promise<void> => {
    if (enviar.ocupado) return;
    if (!conta) {
      setErro("Selecione a conta do depósito.");
      return;
    }
    setErro("");
    try {
      await enviar.executar(confirmar);
    } catch (e) {
      if (!confirmar && ehAntecipado(e)) {
        if (await confirm("Depositar antes do «bom para»?", msgErro(e), "Depositar mesmo assim", true, "Cancelar", protegido)) {
          await depositar(true);
        }
        return;
      }
      setErro(msgErro(e));
    }
  };

  return { contas, conta, setConta, data, setData, erro, depositar: () => depositar(false), depositando: enviar.ocupado, confirmNode: node, sujo: comConta || outraData, fechar: () => (limpar(), onClose()) };
}

export function useDevolverCheque(cheque: Cheque, onDone: () => void, onClose: () => void) {
  const toast = useToast();
  const chave = `fin-cheques:form-devolver:${cheque.id}`;
  const [motivo, setMotivo, limparMotivo, comMotivo] = useCampoDaTela(`${chave}:motivo`, () => "");
  const [data, setData, limparData, outraData] = useCampoDaTela(`${chave}:data`, hoje);
  const [erro, setErro, limparErro] = useCampoDaTela(`${chave}:erro`, () => "");
  const limpar = () => {
    limparMotivo();
    limparData();
    limparErro();
  };
  const salvar = async () => {
    if (!motivo.trim()) return setErro("Informe o motivo da devolução.");
    try {
      await api.call(api.client.POST("/financeiro/cheques/{id}/devolver", { params: { path: { id: cheque.id } }, body: { motivo: motivo.trim(), data } }));
      toast("Cheque devolvido: a parcela reabriu e um aviso foi registrado no cliente");
      limpar();
      onDone();
    } catch (e) {
      setErro(msgErro(e));
    }
  };
  const { executar, ocupado } = useAcaoUnicaDaTela(`fin-cheques:devolver:${cheque.id}`, salvar);
  return { motivo, setMotivo, data, setData, erro, executar, ocupado, sujo: comMotivo || outraData, fechar: () => (limpar(), onClose()) };
}

export function useRepassarCheque(cheque: Cheque, onDone: () => void, onClose: () => void) {
  const toast = useToast();
  const chave = `fin-cheques:form-repassar:${cheque.id}`;
  const [forn, setForn, limparForn, comForn] = useCampoDaTela<{ id: string; nome: string } | null>(`${chave}:fornecedor`, () => null);
  const [conta, setConta, limparConta, comConta] = useCampoDaTela(`${chave}:conta`, () => "");
  const [data, setData, limparData, outraData] = useCampoDaTela(`${chave}:data`, hoje);
  const [erro, setErro, limparErro] = useCampoDaTela(`${chave}:erro`, () => "");
  const limpar = () => {
    limparForn();
    limparConta();
    limparData();
    limparErro();
  };
  const { comGerente, node: gerenteNode } = useCodigoGerente();
  // erro-silencioso: o placeholder do select avisa quando a consulta falha
  const contas = useQuery({
    queryKey: ["cheques", "pagar", forn?.id],
    queryFn: () => api.call(api.client.GET("/financeiro/contas-a-pagar", { params: { query: { pessoa_id: forn!.id, loja_id: "todas", per_page: 100 } } })),
    enabled: !!forn,
    networkMode: "always",
  });
  const abertas = (contas.data?.items ?? []).filter((l) => l.status !== "cancelado" && Number(l.saldo) >= Number(cheque.valor));
  const enviar = useAcaoUnicaDaTela(`fin-cheques:repassar:${cheque.id}`, async (codigo_gerente?: string) => {
    await api.call(api.client.POST("/financeiro/cheques/{id}/repassar", { params: { path: { id: cheque.id } }, body: { lancamento_id: conta, data, codigo_gerente } }));
    toast("Cheque repassado: a conta a pagar foi baixada");
    limpar();
    onDone();
  });
  const executar = async () => {
    if (enviar.ocupado) return;
    if (!conta) {
      setErro("Selecione a conta a pagar.");
      return;
    }
    setErro("");
    try {
      await comGerente(async (codigo_gerente) => {
        await enviar.executar(codigo_gerente);
        return true;
      });
    } catch (e) {
      setErro(msgErro(e));
    }
  };
  const sujo = comForn || comConta || outraData;
  return { forn, setForn, conta, setConta, data, setData, erro, contas, abertas, executar, ocupado: enviar.ocupado, gerenteNode, sujo, fechar: () => (limpar(), onClose()) };
}
