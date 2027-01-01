// Regras compartilhadas do MDF-e (CEL-15B): lista, detalhe, ações (encerrar, cancelar, incluir condutor) e emissão pela carga.
import type { Schemas } from "@nitrous/api-client";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo } from "react";
import { useDebouncedValor } from "../../lib/debounce";
import { msgErro } from "../../lib/erro";
import { useAcaoUnicaDaTela, useEstadoDaTela, useReiniciarNaTela } from "../../lib/estado-da-tela";
import { doEndereco } from "../../lib/filtro-endereco";
import { digits } from "../../lib/format";
import { apiNum } from "../../lib/numeros";
import { api, useCan } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { useConfirm, useToast } from "../../ui/ui";
import { useBaixarArquivo } from "../../ui/useBaixarArquivo";
import { fraseAmbiente } from "./comum";

export type MDFeDoc = Schemas["MDFeDocumento"];

export const STATUS_MDFE: Record<string, { nome: string; cor: string }> = {
  pendente: { nome: "Aguardando a SEFAZ", cor: "amarelo" },
  autorizado: { nome: "Autorizado", cor: "verde" },
  rejeitado: { nome: "Rejeitado", cor: "laranja" },
  encerrado: { nome: "Encerrado", cor: "azul" },
  cancelado: { nome: "Cancelado", cor: "vermelho" },
};

export const formatarChaveMdfe = (c: string) => c.replace(/(.{4})/g, "$1 ").trim();

export type AcaoMdfeTipo = "encerrar" | "cancelar" | "condutor";

export function useMdfeLista() {
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const { baixar, baixando } = useBaixarArquivo();
  const celular = useModoUI() === "celular";
  const { confirm, node: nodeConfirm } = useConfirm();

  const [q, setQ] = useEstadoDaTela("mdfe-lista:q", () => doEndereco("q"));
  const busca = useDebouncedValor(q, 250);
  const [status, setStatus] = useEstadoDaTela("mdfe-lista:status", () => doEndereco("status") || doEndereco("sit"));
  const [detalhe, setDetalhe] = useEstadoDaTela<string | null>("mdfe-lista:detalhe", null);
  const [acao, setAcao] = useEstadoDaTela<{ tipo: AcaoMdfeTipo; doc: MDFeDoc } | null>("mdfe-lista:acao", null);
  const [veiculos, setVeiculos] = useEstadoDaTela("mdfe-lista:veiculos", false);
  const [naoEnc, setNaoEnc] = useEstadoDaTela("mdfe-lista:nao-enc", false);

  const buscaUrl = typeof window === "undefined" ? "" : window.location.search;
  useReiniciarNaTela("mdfe-lista:url", buscaUrl, () => {
    const qUrl = doEndereco("q", buscaUrl);
    const stUrl = doEndereco("status", buscaUrl) || doEndereco("sit", buscaUrl);
    if (qUrl) setQ(qUrl);
    if (stUrl) setStatus(stUrl);
  });

  const query = useMemo(
    () => ({ q: busca || undefined, status: (status || undefined) as "autorizado" | undefined }),
    [busca, status],
  );
  // erro-silencioso: quem usa o hook trata a falha com CorpoDaLista/ListaCelular
  const lista = useQuery({
    queryKey: ["fiscal-mdfe", query],
    queryFn: () => api.call(api.client.GET("/fiscal/mdfe", { params: { query: { ...query, per_page: 100 } } })),
    placeholderData: keepPreviousData,
  });
  const itens = lista.data?.items ?? [];
  const invalidar = () => qc.invalidateQueries({ queryKey: ["fiscal-mdfe"] });

  const { executar: executarConsulta, ocupado: consultando } = useAcaoUnicaDaTela("mdfe-lista:consultar", async (d: MDFeDoc) => {
    try {
      const r = await api.call(api.client.POST("/fiscal/mdfe/{id}/consultar", { params: { path: { id: d.id } } }));
      void invalidar();
      toast(`MDF-e nº ${r.numero}: ${STATUS_MDFE[r.status]?.nome ?? r.status}`);
    } catch (e) {
      toast(msgErro(e, "Não foi possível consultar a SEFAZ."), "erro");
    }
  });

  // A consulta pode mudar a situação do manifesto: no celular, pergunta antes (fora da trava) e diz o ambiente.
  const consultar = async (d: MDFeDoc) => {
    if (celular && !(await confirm(`Consultar o MDF-e nº ${d.numero} na SEFAZ?`, `${fraseAmbiente(d.ambiente)} A situação do manifesto é atualizada com a resposta.`, "Consultar", false, "Cancelar", true))) return;
    await executarConsulta(d);
  };

  const editar = can("fiscal.mdfe.emitir");
  const podeCancelar = can("fiscal.mdfe.cancelar");

  return {
    can, editar, podeCancelar, baixar, baixando,
    q, setQ, status, setStatus, detalhe, setDetalhe, acao, setAcao, veiculos, setVeiculos, naoEnc, setNaoEnc,
    query, lista, falhou: lista.isError, itens, invalidar, consultar, consultando, nodeConfirm,
  };
}

export type AcaoMdfeEstado = { justificativa: string; uf: string; mun: string; nome: string; cpf: string; erro: string };
const ACAO_VAZIA: AcaoMdfeEstado = { justificativa: "", uf: "", mun: "", nome: "", cpf: "", erro: "" };

export function useAcaoMdfe(tipo: AcaoMdfeTipo, doc: MDFeDoc, onFeito: () => void, onFechar: () => void) {
  const toast = useToast();
  const modo = useModoUI();
  const celular = modo === "celular";
  const { confirm, node: nodeConfirm } = useConfirm();
  const chave = `mdfe-acao:${tipo}:${doc.id}`;
  const [st, setSt] = useEstadoDaTela<AcaoMdfeEstado>(chave, ACAO_VAZIA);
  const limpar = () => setSt(ACAO_VAZIA);
  const fechar = () => {
    limpar();
    onFechar();
  };

  const { executar: executarEnvio, ocupado: enviando } = useAcaoUnicaDaTela(`${chave}:enviar`, async () => {
    setSt((a) => ({ ...a, erro: "" }));
    const path = { id: doc.id };
    try {
      if (tipo === "cancelar") {
        await api.call(api.client.POST("/fiscal/mdfe/{id}/cancelar", { params: { path }, body: { justificativa: st.justificativa } }));
      } else if (tipo === "encerrar") {
        await api.call(api.client.POST("/fiscal/mdfe/{id}/encerrar", { params: { path }, body: { uf: st.uf || undefined, municipio_codigo: st.mun || undefined } }));
      } else {
        await api.call(api.client.POST("/fiscal/mdfe/{id}/condutores", { params: { path }, body: { nome: st.nome, cpf: digits(st.cpf) } }));
      }
      toast(tipo === "cancelar" ? "MDF-e cancelado" : tipo === "encerrar" ? "MDF-e encerrado" : "Condutor incluído");
      limpar();
      onFeito();
    } catch (e) {
      const m = msgErro(e, "Não foi possível concluir.");
      setSt((a) => ({ ...a, erro: m }));
      if (celular) toast(m, "erro"); // o aviso aparece mesmo que a folha já tenha saído
    }
  });

  // No celular, todo evento enviado à SEFAZ (encerrar, cancelar e incluir condutor) confirma com guarda de 500 ms, fora da
  // trava, e diz o ambiente do manifesto.
  const enviar = async () => {
    if (celular) {
      const [pergunta, efeito, verbo] = ({
        cancelar: [`Confirmar cancelamento do MDF-e nº ${doc.numero}?`, "O cancelamento é enviado à SEFAZ e não pode ser desfeito.", "Cancelar MDF-e"],
        encerrar: [`Confirmar encerramento do MDF-e nº ${doc.numero}?`, "O encerramento informa o fim da viagem à SEFAZ e não pode ser desfeito.", "Encerrar MDF-e"],
        condutor: [`Incluir o condutor no MDF-e nº ${doc.numero}?`, `A inclusão de ${st.nome.trim()} é enviada à SEFAZ e não pode ser desfeita.`, "Incluir condutor"],
      } as const)[tipo];
      if (!(await confirm(pergunta, `${fraseAmbiente(doc.ambiente)} ${efeito}`, verbo, tipo === "cancelar", "Voltar", true))) return;
    }
    await executarEnvio();
  };

  const titulo = tipo === "cancelar" ? "Cancelar o MDF-e" : tipo === "encerrar" ? "Encerrar o MDF-e" : "Incluir condutor";
  const verbo = tipo === "cancelar" ? "Cancelar MDF-e" : tipo === "encerrar" ? "Encerrar MDF-e" : "Incluir condutor";
  const pronto = tipo === "cancelar" ? st.justificativa.trim().length >= 15 : tipo === "condutor" ? st.nome.trim().length >= 2 && digits(st.cpf).length === 11 : true;
  const sujo = st.justificativa.trim() !== "" || st.uf !== "" || st.mun !== "" || st.nome.trim() !== "" || st.cpf.trim() !== "";

  return { st, setSt, enviar, enviando, fechar, titulo, verbo, pronto, sujo, nodeConfirm };
}

export type EmitirMdfeEstado = {
  veiculo: string;
  percurso: string | null;
  reboques: string[];
  peso: string | null;
  outro: boolean;
  nome: string;
  cpf: string;
  lacres: string;
  erro: string;
  cadastro: boolean;
};

const EMITIR_VAZIO: EmitirMdfeEstado = {
  veiculo: "", percurso: null, reboques: [], peso: null, outro: false, nome: "", cpf: "", lacres: "", erro: "", cadastro: false,
};

export function useEmitirMdfe(entregaId: string, onEmitido: (d: MDFeDoc) => void, onFechar: () => void) {
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const modo = useModoUI();
  const celular = modo === "celular";
  const { confirm, node: nodeConfirm } = useConfirm();
  const chave = `mdfe-emitir:${entregaId}`;
  const [st, setSt] = useEstadoDaTela<EmitirMdfeEstado>(chave, EMITIR_VAZIO);
  const limpar = () => setSt(EMITIR_VAZIO);
  const fechar = () => {
    limpar();
    onFechar();
  };

  // erro-silencioso: quem usa o hook trata a falha com ErroCarregar
  const preparo = useQuery({
    queryKey: ["fiscal-mdfe-preparo", entregaId],
    queryFn: () => api.call(api.client.GET("/fiscal/mdfe/preparo", { params: { query: { entrega_id: entregaId } } })),
    staleTime: 0,
  });
  const p = preparo.data;
  const tracoes = (p?.veiculos ?? []).filter((v) => !v.reboque);
  const rebs = (p?.veiculos ?? []).filter((v) => v.reboque);
  const veiculoAtual = st.veiculo || (p?.veiculo_id && tracoes.some((v) => v.id === p.veiculo_id) ? p.veiculo_id : tracoes.length === 1 ? tracoes[0]!.id : "");
  const veic = tracoes.find((v) => v.id === veiculoAtual);
  const percursoAtual = st.percurso ?? (p?.percurso_ufs ?? []).join(", ");
  const nomeCondutor = veic?.condutor_nome || p?.condutor_nome || "";
  const cpfCondutor = veic?.condutor_nome ? veic.condutor_cpf : p?.condutor_cpf ?? "";
  const pesoAtual = st.peso ?? (p && Number(p.peso_kg) > 0 ? String(Number(p.peso_kg)) : "");
  const semCpf = !st.outro && !!p && digits(cpfCondutor).length !== 11;

  const { executar: executarEmitir, ocupado: emitindo } = useAcaoUnicaDaTela(`${chave}:enviar`, async () => {
    setSt((a) => ({ ...a, erro: "" }));
    try {
      const d = await api.call(
        api.client.POST("/fiscal/mdfe", {
          body: {
            entrega_id: entregaId,
            veiculo_id: veiculoAtual,
            reboque_ids: st.reboques,
            peso_kg: apiNum(pesoAtual),
            ...(st.outro ? { condutor_nome: st.nome, condutor_cpf: digits(st.cpf) } : {}),
            lacres: st.lacres.split(",").map((l) => l.trim()).filter(Boolean),
            percurso_ufs: percursoAtual.split(/[,\s]+/).map((u) => u.trim().toUpperCase()).filter(Boolean),
          },
        }),
      );
      void qc.invalidateQueries({ queryKey: ["fiscal-mdfe"] });
      toast(`MDF-e nº ${d.numero} ${d.status === "autorizado" ? "autorizado" : "enviado"}`);
      limpar();
      onEmitido(d);
    } catch (e) {
      const m = msgErro(e, "Não foi possível emitir o MDF-e.");
      setSt((a) => ({ ...a, erro: m }));
      if (celular) toast(m, "erro");
      void qc.invalidateQueries({ queryKey: ["fiscal-mdfe"] });
    }
  });

  const emitir = async () => {
    if (celular) {
      const ok = await confirm(
        `Emitir o MDF-e da carga nº ${p?.entrega_numero ?? ""}?`,
        `${fraseAmbiente(p?.ambiente)} O manifesto será enviado à SEFAZ. Depois de autorizado, só pode ser encerrado ou cancelado.`,
        "Emitir MDF-e",
        false,
        "Cancelar",
        true,
      );
      if (!ok) return;
    }
    await executarEmitir();
  };

  const bloqueado = !p || p.pendencias.length > 0 || !!p.mdfe_ativo;
  const pronto = !bloqueado && !!veiculoAtual && !!veic?.fiscal_ok && Number(apiNum(pesoAtual)) > 0 && (!st.outro || (st.nome.trim().length >= 2 && digits(st.cpf).length === 11)) && !semCpf;
  const sujo = st.veiculo !== "" || st.percurso !== null || st.reboques.length > 0 || st.peso !== null || st.outro || st.lacres.trim() !== "";

  return {
    can, preparo, p, st, setSt, tracoes, rebs, veiculoAtual, veic, percursoAtual, nomeCondutor, cpfCondutor, pesoAtual, semCpf,
    emitir, emitindo, fechar, bloqueado, pronto, sujo, nodeConfirm,
  };
}
