// Regras, tipos, filtros e hooks compartilhados de Cotações (computador, tablet e celular — CEL-10).
// A vista do celular consome os mesmos hooks e consultas da tela do computador, sem duplicar lógica.
import { ApiError, type Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import { lerTodasAsPaginas } from "../../lib/csv";
import { msgCampos, msgErroSimples, temErrosDeCampo } from "../../lib/erro";
import { contagem, digits, plural } from "../../lib/format";
import { useIrParaErro } from "../../lib/ir-para-erro";
import { useCustoOculto } from "../../lib/listas-apoio";
import { apiNum, inteiro, parseNum, quantidadeEditavel } from "../../lib/numeros";
import { api } from "../../lib/session";
import { acaoConflitoDeEdicao } from "../../lib/versao-edicao";
import type { Tom } from "../../ui/celular/Linha";
import { useCodigoGerente } from "../../ui/CodigoGerenteModal";
import { erroDoDetalhe } from "../../ui/ErroCarregar";
import { useConfirm, useToast } from "../../ui/ui";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { useAvisarFalha } from "../../ui/useAvisarFalha";
import { useCopiar } from "../../ui/useCopiar";
import { dataBRd, hoje, periodoDoMes, type Periodo } from "./comum";

/** Teto da leitura dos produtos de um fornecedor na cotação (ROB-30); acima dele o aviso diz que parou. */
export const MAX_PRODUTOS_FORNECEDOR = 50_000;

export const SIT: Record<string, { l: string; c: string; tom: Tom }> = {
  rascunho: { l: "Rascunho", c: "s-draft", tom: "neutro" },
  aguardando: { l: "Aguardando respostas", c: "s-wait", tom: "aviso" },
  respondida: { l: "Respondida", c: "s-info", tom: "info" },
  compra_gerada: { l: "Compra gerada", c: "s-ok", tom: "sucesso" },
};

export type FornF = { fornecedor_id: string; nome: string; email: string; celular: string };
export type ItemF = { item_id: string; foto_id?: string | null; nome: string; codigo: string; detalhes: string; quantidade: string; unidade: string };

export type BuscaCotacoesUrl = { prazo?: string; loja_id?: string; sem_compra?: boolean; de?: string; ate?: string; numero?: string; respondido?: string };

export type EstadoListaCotacoes = {
  escolhido: Periodo | null;
  numero: string;
  prazoEscolhido: string;
  produto: { id: string; nome: string } | null;
  loja: string;
  resp: string;
  forn: { id: string; nome: string } | null;
};

const ISO_DIA = /^\d{4}-\d{2}-\d{2}$/;

export function estadoInicialCotacoes(busca: BuscaCotacoesUrl): EstadoListaCotacoes {
  const escolhido: Periodo | null =
    busca.de && busca.ate && ISO_DIA.test(busca.de) && ISO_DIA.test(busca.ate)
      ? { de: busca.de, ate: busca.ate, rotulo: `${dataBRd(busca.de)} a ${dataBRd(busca.ate)}` }
      : null;
  return {
    escolhido,
    numero: busca.numero ? digits(busca.numero) : "",
    prazoEscolhido: "",
    produto: null,
    loja: busca.loja_id ?? "",
    resp: busca.respondido === "sim" || busca.respondido === "nao" ? busca.respondido : "",
    forn: null,
  };
}

export function filtrosDaListaCotacoes(e: EstadoListaCotacoes, busca: BuscaCotacoesUrl) {
  const prazo = e.prazoEscolhido || busca.prazo;
  // por número ou por prazo, o que se procura pode ser de qualquer época: sem período escolhido, vale todo o período
  const periodo = e.escolhido ?? (prazo || e.numero ? { de: "", ate: "", rotulo: "Todo o período" } : periodoDoMes());
  const filtros = {
    de: periodo.de || undefined,
    ate: periodo.ate || undefined,
    respondido: (e.resp || undefined) as "sim" | undefined,
    fornecedor_id: e.forn?.id,
    numero: e.numero || undefined,
    prazo,
    item_id: e.produto?.id,
    loja_id: e.loja || busca.loja_id,
    sem_compra: busca.sem_compra || undefined,
  };
  return { prazo, periodo, filtros };
}

export function filtrosAtivosCotacoes(e: EstadoListaCotacoes, busca: BuscaCotacoesUrl): number {
  return (e.forn ? 1 : 0) + (e.produto ? 1 : 0) + (e.prazoEscolhido || busca.prazo ? 1 : 0) + (e.loja || busca.loja_id ? 1 : 0);
}

export function useCotacoesExcluir(aoLimpar: () => void) {
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const avisarFalha = useAvisarFalha(); // ROB-86: a API recusar a exclusão avisa; a seleção e a lista ficam como estavam
  const excluir = avisarFalha(async (ids: string[]) => {
    if (!(await confirm(`Excluir ${contagem(ids.length, "cotação", "cotações")}?`, "Os links enviados aos fornecedores serão desativados.", "Excluir", true))) return;
    await api.call(api.client.POST("/cotacoes/excluir", { body: { ids } }));
    aoLimpar();
    toast("Cotações excluídas");
    qc.invalidateQueries({ queryKey: ["cotacoes"] });
  }, "Não foi possível excluir as cotações.");
  return { excluir, node };
}

export function useCotacaoForm(id?: string, aoLiberarSaida?: () => void) {
  const nav = useNavigate();
  const custoOculto = useCustoOculto();
  const qc = useQueryClient();
  const toast = useToast();
  // erro-silencioso: erro exibido via erroDoDetalhe + ErroCarregar em Cotacoes.tsx e CotacaoFormCelular.tsx
  const existente = useQuery({ queryKey: ["cotacao", id], enabled: !!id, queryFn: () => api.call(api.client.GET("/cotacoes/{id}", { params: { path: { id: id! } } })) });
  // erro-silencioso: só preenche o texto padrão das observações da cotação nova; sem ele o campo começa vazio
  const config = useQuery({ queryKey: ["estoque-config"], queryFn: () => api.call(api.client.GET("/estoque/configuracoes")), retry: false });
  const [data, setData] = useState(hoje());
  const [prazo, setPrazo] = useState("");
  const [forns, setForns] = useState<FornF[]>([]);
  const [itens, setItens] = useState<ItemF[]>([]);
  const [obsF, setObsF] = useState("");
  const [obsI, setObsI] = useState("");
  const [extras, setExtras] = useState<Record<string, unknown>>({});
  const [erros, setErros] = useState<Record<string, string>>({});
  // UX-22b: e-mail do fornecedor e quantidade da grade marcam o erro com `input.invalid`, não com o `Field`
  const irParaErro = useIrParaErro(".has-error, input.invalid");
  const [salvando, setSalvando] = useState(false);
  const [carregandoDe, setCarregandoDe] = useState<string | null>(null);
  const [versao, setVersao] = useState<string>();
  // ROB-56: sujo = alguém digitou ou mexeu nas listas (onInput da tela e as ações sem «input»); o texto padrão e o registro carregado não contam
  const [tocou, setTocou] = useState(false);

  useEffect(() => {
    if (!id && config.data?.texto_cotacoes && !obsF) setObsF(config.data.texto_cotacoes);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- texto padrão só quando a configuração chega; não sobrescreve o que a pessoa digitou
  }, [config.data]);
  useEffect(() => {
    const d = existente.data;
    if (!d || versao || (id && d.id !== id)) return;
    setData(d.data);
    setPrazo(d.prazo);
    setForns(d.fornecedores.map((f) => ({ fornecedor_id: f.fornecedor_id, nome: f.fornecedor_nome, email: f.email, celular: f.celular })));
    setItens(d.itens.map((i) => ({ item_id: i.item_id, foto_id: i.foto_id, nome: i.nome, codigo: "", detalhes: i.detalhes, quantidade: quantidadeEditavel(i.quantidade), unidade: i.unidade })));
    setObsF(d.obs_fornecedor);
    setObsI(d.obs_internas);
    setExtras(d.campos_extras);
    setVersao(d.atualizado_em);
  }, [existente.data, versao, id]);

  const addForn = (p: Schemas["PessoaResumo"]) => {
    if (forns.some((f) => f.fornecedor_id === p.id)) return;
    setTocou(true);
    setForns((fs) => [...fs, { fornecedor_id: p.id, nome: p.nome, email: p.email ?? "", celular: p.celular ?? "" }]);
  };
  const carregarItens = async (f: FornF) => {
    if (carregandoDe) return;
    setTocou(true);
    setCarregandoDe(f.fornecedor_id);
    try {
      // ROB-30: todos os produtos do fornecedor, não só os 200 da primeira página (até o teto de lerTodasAsPaginas, com aviso).
      let cortado = false;
      const produtos = await lerTodasAsPaginas((page, per_page) => api.call(api.client.GET("/produtos", { params: { query: { fornecedor_id: f.fornecedor_id, ativo: "true", page, per_page } } })), {
        porPagina: 200,
        maximo: MAX_PRODUTOS_FORNECEDOR,
        avisar: () => {
          cortado = true;
        },
      });
      const novos = produtos.filter((p) => !p.possui_variacoes && !itens.some((i) => i.item_id === p.id));
      setItens((is) => [...is, ...novos.map((p) => ({ item_id: p.id, foto_id: p.foto_id, nome: p.nome, codigo: p.codigo, detalhes: "", quantidade: "", unidade: p.unidade_sigla }))]);
      const corte = cortado ? ` (só os primeiros ${inteiro(MAX_PRODUTOS_FORNECEDOR)} do fornecedor)` : "";
      toast(novos.length ? `${novos.length} ${plural(novos.length, "produto", "produtos")} de ${f.nome} ${plural(novos.length, "carregado", "carregados")}${corte}` : `Nenhum produto novo vinculado a ${f.nome}.`);
    } catch (e) {
      toast(msgErroSimples(e, `Não foi possível carregar os produtos de ${f.nome}.`), "erro");
    } finally {
      setCarregandoDe(null);
    }
  };
  const salvar = async (enviar: boolean) => {
    if (id && !versao) return;
    setSalvando(true);
    setErros({});
    const body: Schemas["CotacaoInput"] = {
      versao,
      data,
      prazo,
      fornecedores: forns.map((f) => ({ fornecedor_id: f.fornecedor_id, email: f.email, celular: f.celular })),
      itens: itens.map((i) => ({ item_id: i.item_id, detalhes: i.detalhes, quantidade: apiNum(i.quantidade), unidade: i.unidade })),
      obs_fornecedor: obsF,
      obs_internas: obsI,
      campos_extras: extras,
    };
    try {
      const c = id ? await api.call(api.client.PUT("/cotacoes/{id}", { params: { path: { id } }, body })) : await api.call(api.client.POST("/cotacoes", { body }));
      if (enviar) {
        const r = await api.call(api.client.POST("/cotacoes/{id}/enviar", { params: { path: { id: c.id } }, body: {} }));
        toast(r.sem_email ? (custoOculto ? "Envio de e-mail desativado: solicite a quem tem acesso aos custos o envio dos links." : "Envio de e-mail desativado: copie os links na cotação.") : `Cotação nº ${c.numero} enviada para ${contagem(r.enviados, "fornecedor", "fornecedores")}`);
      } else toast(`Cotação nº ${c.numero} salva`);
      qc.invalidateQueries({ queryKey: ["cotacoes"] });
      qc.invalidateQueries({ queryKey: ["cotacao", c.id] });
      aoLiberarSaida?.();
      void nav({ to: "/estoque/cotacoes/$id", params: { id: c.id } });
    } catch (e) {
      if (e instanceof ApiError) {
        setErros(e.fields);
        if (temErrosDeCampo(e)) irParaErro();
        toast(msgCampos(e), "erro", acaoConflitoDeEdicao(e));
      } else toast("Não foi possível salvar agora.", "erro");
    } finally {
      setSalvando(false);
    }
  };

  return {
    existente, falhaDetalhe: erroDoDetalhe(existente), data, setData, prazo, setPrazo, forns, setForns, itens, setItens, obsF, setObsF, obsI, setObsI,
    extras, setExtras, erros, salvando, carregandoDe, versao, tocou, setTocou, addForn, carregarItens, salvar,
  };
}

export function useCotacaoVer(id: string) {
  const [copiarComAviso] = useCopiar();
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const { comGerente, node: gerenteNode } = useCodigoGerente();
  const custoOculto = useCustoOculto(); // custo-58: preços e links do fornecedor não vêm
  // erro-silencioso: erro exibido via erroDoDetalhe + ErroCarregar em Cotacoes.tsx e CotacaoVerCelular.tsx
  const q = useQuery({ queryKey: ["cotacao", id], queryFn: () => api.call(api.client.GET("/cotacoes/{id}", { params: { path: { id } } })) });

  const { executar: enviar, ocupado: enviando } = useAcaoUnica(async () => {
    try {
      const r = await api.call(api.client.POST("/cotacoes/{id}/enviar", { params: { path: { id } }, body: {} }));
      toast(r.sem_email ? (custoOculto ? "Envio de e-mail desativado: solicite a quem tem acesso aos custos o envio dos links." : "Envio de e-mail desativado: use “Copiar links”.") : `Enviada para ${contagem(r.enviados, "fornecedor", "fornecedores")}`);
      qc.invalidateQueries({ queryKey: ["cotacao", id] });
      qc.invalidateQueries({ queryKey: ["link-publico"] }); // enviar renova a validade dos links
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível enviar."), "erro");
    }
  });

  const { executar: gerar, ocupado: gerando } = useAcaoUnica(async (modo: "fornecedor" | "melhor_preco", fornecedor_id?: string) => {
    const c = q.data;
    if (!c) return;
    try {
      // COM-02: fornecedor em espera pede confirmação; bloqueado o servidor recusa (com o motivo)
      const envolvidos = c.fornecedores.filter((f) => (modo === "fornecedor" ? f.fornecedor_id === fornecedor_id : c.itens.some((it) => it.melhor_fornecedor_id === f.fornecedor_id)));
      const espera = envolvidos.filter((f) => f.compra_situacao.situacao === "em_espera");
      if (espera.length && !envolvidos.some((f) => f.compra_situacao.situacao === "bloqueado")) {
        const ok = await confirm("Fornecedor em espera", espera.map((f) => `${f.fornecedor_nome}: ${f.compra_situacao.motivo || "sem motivo informado"}`).join("\n"), "Gerar mesmo assim");
        if (!ok) return;
      }
      const r = await comGerente((codigo_gerente) =>
        api.call(api.client.POST("/cotacoes/{id}/gerar-compras", { params: { path: { id } }, body: { modo, fornecedor_id, codigo_gerente, ...(espera.length ? { confirmar_fornecedor_em_espera: true } : {}) } })),
      );
      if (!r) return;
      qc.invalidateQueries({ queryKey: ["cotacao", id] });
      qc.invalidateQueries({ queryKey: ["compras-produtos"] }); // chave-dinamica: [rota, …] em estoque/Compras.tsx (rota = RotaCompra)
      toast(r.compras.length === 1 ? `Compra nº ${r.compras[0].numero} criada em ${r.compras[0].situacao.nome}. Confira e confirme.` : `${r.compras.length} compras criadas em ${r.compras[0].situacao.nome}.`);
      r.avisos?.forEach((a) => toast(a, "erro")); // anexo da cotação que não pôde ser copiado
      const rota = r.compras[0].tipo === "servico" ? "compras-servicos" : "compras-produtos";
      if (r.compras.length === 1) void nav({ to: `/estoque/${rota}/$id/editar`, params: { id: r.compras[0].id } });
      else void nav({ to: `/estoque/${rota}` });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível gerar a compra."), "erro");
    }
  });

  const copiar = async () => {
    const c = q.data;
    if (!c) return;
    await copiarComAviso(c.fornecedores.filter((f) => f.link).map((f) => `${f.fornecedor_nome}: ${f.link}`).join("\n"), {
      ok: "Links copiados",
      falha: "Não foi possível copiar os links. Selecione o texto e copie com Ctrl+C.",
    });
  };

  const c = q.data;
  const totais = c ? c.fornecedores.map((f) => parseNum(f.total) || Infinity) : [];
  const menorTotal = custoOculto || totais.length === 0 ? NaN : Math.min(...totais); // custo-58: sem valores não há menor preço

  return { q, falhaDetalhe: erroDoDetalhe(q), c, custoOculto, totais, menorTotal, enviar, enviando, gerar, gerando, copiar, confirm, node, gerenteNode, qc };
}
