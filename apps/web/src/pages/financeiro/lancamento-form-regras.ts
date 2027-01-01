// Regras e gancho compartilhados do formulário de conta a pagar e a receber (computador, tablet e celular).
import { ehProblema, type Schemas } from "@nitrous/api-client";
import { useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useEffect, useMemo, useRef } from "react";
import { somaDias } from "../../lib/datas";
import { MSG_CONFIRA_CAMPOS } from "../../lib/erro";
import { useAcaoUnicaDaTela, useEstadoDaTela, useIntencaoDaTela, useReiniciarNaTela } from "../../lib/estado-da-tela";
import { cabecalhoIdempotencia, recusaDefinitiva } from "../../lib/idempotencia";
import { useIrParaErro } from "../../lib/ir-para-erro";
import { useCentros } from "../../lib/listas-apoio";
import { n2, paraCentavos, parseNum } from "../../lib/numeros";
import { api, useCan, useMe } from "../../lib/session";
import { acaoDoConflito } from "../../lib/versao-edicao";
import { useCodigoGerente } from "../../ui/CodigoGerenteModal";
import { erroDoDetalhe } from "../../ui/ErroCarregar";
import { historicoAssentado } from "../../ui/layers";
import { useToast } from "../../ui/ui";
import { lerRascunho, limparRascunho, valorDoRascunho, type RascunhoIA } from "./AdicionarIA";
import { classificacaoParaApi, classificacaoVazia, type Classificacao } from "./BaixaClassificacao";
import type { CodigoLido } from "./CodigoBarrasCampo";
import { contasDoPlano, errosDe, hoje, n4, ROTA, useFinContas, useFinFormas, useFinPlano, useFinTabelasRateio, type EntidadeSel, type EntidadeTipo, type Tipo } from "./comum";
import type { LinhaRateio } from "./Rateio";

export type Parcela = { vencimento: string; valor: string };

/** Mesma divisão do servidor: parcelas iguais e a diferença de centavos na última. */
export function dividir(total: number, n: number): number[] {
  const base = Math.floor(paraCentavos(total) / n);
  const out = Array(n).fill(base / 100);
  out[n - 1] = (paraCentavos(total) - base * (n - 1)) / 100;
  return out;
}

export type EstadoForm = {
  descricao: string;
  competencia: string;
  valor: string;
  desconto: string;
  juros: string;
  tarifa: string;
  entidadeTipo: EntidadeTipo;
  entidade: EntidadeSel | null;
  plano: string;
  centro: string;
  rateio: LinhaRateio[];
  parcelado: boolean;
  recorrente: boolean;
  qtd: string;
  intervalo: string;
  itens: Parcela[] | null;
  vencimento: string;
  forma: string;
  conta: string;
  pago: "" | "sim" | "nao";
  dataPagamento: string;
  nfe: string;
  nfse: string;
  codigoBarras: string;
  obs: string;
  extras: Record<string, unknown>;
};

export const estadoFormVazio = (tipo: Tipo): EstadoForm => ({
  descricao: "",
  competencia: hoje(),
  valor: "",
  desconto: "",
  juros: "",
  tarifa: "",
  entidadeTipo: tipo === "pagar" ? "fornecedor" : "cliente",
  entidade: null,
  plano: "",
  centro: "",
  rateio: [],
  parcelado: false,
  recorrente: false,
  qtd: "2",
  intervalo: "30",
  itens: null,
  vencimento: "",
  forma: "",
  conta: "",
  pago: "",
  dataPagamento: hoje(),
  nfe: "",
  nfse: "",
  codigoBarras: "",
  obs: "",
  extras: {},
});

/** Campos que vivem em «Mais opções» no formulário do celular: se algum tiver erro do servidor, a seção abre sozinha. */
export const CAMPOS_MAIS_OPCOES = new Set([
  "competencia",
  "centro_custo_id",
  "rateio",
  "desconto",
  "juros",
  "nfe",
  "nfse",
  "observacao",
  "campos_extras",
]);

/** Gancho compartilhado de `LancamentoForm` (computador/tablet) e `LancamentoFormCelular` (celular). */
export function useLancamentoForm(tipo: Tipo, id?: string, aoErro?: (erros: Record<string, string>) => void) {
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const me = useMe();
  const can = useCan();
  // erro-silencioso: devolvidas ao chamador; LancamentoForm e LancamentoFormCelular exibem ErroApoio
  const plano = useFinPlano();
  // erro-silencioso: devolvida ao chamador; exibida no ErroApoio
  const centros = useCentros();
  // erro-silencioso: devolvida ao chamador; exibida no ErroApoio
  const formas = useFinFormas();
  // erro-silencioso: devolvida ao chamador; exibida no ErroApoio
  const contas = useFinContas();
  // erro-silencioso: devolvida ao chamador; exibida no RateioModal
  const tabelas = useFinTabelasRateio();
  const base = ROTA[tipo] as "/financeiro/contas-a-pagar";
  const prefixo = `fin-form:${tipo}:${id ?? "novo"}`;

  const [f, setF] = useEstadoDaTela<EstadoForm>(`${prefixo}:f`, () => estadoFormVazio(tipo));
  const [erros, setErros] = useEstadoDaTela<Record<string, string>>(`${prefixo}:erros`, {});
  const irParaErro = useIrParaErro();
  const [classif, setClassif] = useEstadoDaTela<Classificacao>(`${prefixo}:classif`, classificacaoVazia);
  const [rateioAberto, setRateioAberto] = useEstadoDaTela(`${prefixo}:rateio`, false);
  const [versao, setVersao] = useEstadoDaTela<string | undefined>(`${prefixo}:versao`, undefined);
  const [tocou, setTocou] = useEstadoDaTela(`${prefixo}:tocou`, false);
  const [carregadoDe, setCarregadoDe] = useEstadoDaTela<string>(`${prefixo}:carregado`, "");
  const [motivo, setMotivo] = useEstadoDaTela<string | null>(`${prefixo}:motivo`, null);
  const [liberarRef] = useEstadoDaTela<{ fn?: () => void }>(`${prefixo}:liberar`, () => ({}));
  const alterado = useRef(tocou);
  alterado.current = tocou;

  // garante que um registro anterior nunca sobrescreve outro ao navegar entre ids
  useReiniciarNaTela(`${prefixo}:chave`, [tipo, id ?? "novo"], () => {
    setF(estadoFormVazio(tipo));
    setErros({});
    setClassif(classificacaoVazia);
    setRateioAberto(false);
    setVersao(undefined);
    setTocou(false);
    setCarregadoDe("");
    setMotivo(null);
  });

  const intencao = useIntencaoDaTela(`${prefixo}:intencao`);
  // o motivo da exceção já enviado vale para o reenvio do mesmo conteúdo: sem resposta, «Salvar» repete o pedido inteiro, com a mesma chave
  const [motivoEnviado] = useEstadoDaTela<{ corpo?: string; motivo?: string }>(`${prefixo}:motivo-enviado`, () => ({}));
  const { comGerente, node: gerenteNode } = useCodigoGerente();

  const set = <K extends keyof EstadoForm>(k: K, v: EstadoForm[K]) => {
    alterado.current = true;
    setTocou(true);
    setF((x) => ({ ...x, [k]: v }));
  };

  // erro-silencioso: devolvida ao chamador; LancamentoForm e LancamentoFormCelular exibem ErroCarregar
  const atual = useQuery({
    queryKey: [tipo, "detalhe", id],
    enabled: !!id,
    queryFn: () => api.call(api.client.GET(`${base}/{id}` as "/financeiro/contas-a-pagar/{id}", { params: { path: { id: id! } } })),
  });
  const l = atual.data;

  useEffect(() => {
    if (!l || !id || l.id !== id || alterado.current || carregadoDe === id) return;
    setVersao(l.atualizado_em);
    setCarregadoDe(id);
    setF((x) => ({
      ...x,
      descricao: l.descricao,
      competencia: l.competencia,
      valor: n2(parseNum(l.valor_base)),
      desconto: parseNum(l.desconto) ? n2(parseNum(l.desconto)) : "",
      juros: parseNum(l.juros) ? n2(parseNum(l.juros)) : "",
      entidadeTipo: (l.entidade_tipo || x.entidadeTipo) as EntidadeTipo,
      entidade: l.entidade_id ? { id: l.entidade_id, nome: l.entidade_nome, tipo: (l.entidade_tipo || "fornecedor") as EntidadeTipo } : null,
      plano: l.plano_conta_id,
      centro: l.centro_custo_id ?? "",
      rateio: l.rateio.map((r) => ({ plano: r.plano_conta_id, centro: r.centro_custo_id ?? "", percentual: n4(parseNum(r.percentual)) })),
      vencimento: l.vencimento,
      forma: l.forma_pagamento_id,
      conta: l.conta_bancaria_id,
      nfe: l.nfe,
      nfse: l.nfse,
      codigoBarras: l.codigo_barras,
      obs: l.observacao,
      extras: l.campos_extras ?? {},
    }));
  }, [l, id, carregadoDe, setCarregadoDe, setF, setVersao]);

  const lojaId = me.data?.loja_atual?.id;
  const formasTipo = (formas.data ?? []).filter((x) => x.ativo && (x.disponivel_em === "pagar_receber" || x.disponivel_em === tipo));
  const contasLoja = (contas.data?.items ?? []).filter((c) => c.ativo && (!lojaId || c.loja_ids.includes(lojaId)));

  useEffect(() => {
    if (id || f.forma || formasTipo.length === 0) return;
    const fm = formasTipo[0];
    setF((x) => ({ ...x, forma: fm.id, conta: x.conta || fm.conta_bancaria_id || contasLoja[0]?.id || "" }));
    // eslint-disable-next-line react-hooks/exhaustive-deps -- forma padrão só quando chegam formas e contas; a escolha da pessoa não dispara de novo
  }, [formas.data, contas.data, id]);

  useEffect(() => {
    if (id || f.conta || contasLoja.length === 0) return;
    const fm = formasTipo.find((x) => x.id === f.forma);
    const padrao = fm?.conta_bancaria_id && contasLoja.some((c) => c.id === fm.conta_bancaria_id) ? fm.conta_bancaria_id : contasLoja[0].id;
    setF((x) => (x.conta ? x : { ...x, conta: padrao }));
    // eslint-disable-next-line react-hooks/exhaustive-deps -- conta padrão só quando chegam formas, contas ou muda a forma; as listas derivadas mudam a cada render
  }, [contas.data, formas.data, f.forma, f.conta, id, lojaId]);

  useEffect(() => {
    if (!id && !f.vencimento) {
      setF((x) => ({ ...x, vencimento: hoje() }));
    }
  }, [id, f.vencimento, setF]);

  // FIN-02 («Adicionar com IA»): o rascunho guardado pela lista pré-preenche o formulário novo, uma vez; quem salva é a pessoa
  const rascunho = useRef<RascunhoIA | null | undefined>(undefined);
  if (rascunho.current === undefined) rascunho.current = id ? null : lerRascunho(tipo);
  const podeBaixar = can("financeiro.baixar");
  useEffect(() => {
    const r = rascunho.current;
    if (!r || !formas.data || !contas.data) return;
    rascunho.current = null;
    limparRascunho();
    const contaOk = r.conta && contasLoja.some((c) => c.id === r.conta?.id) ? r.conta.id : "";
    setF((x) => ({
      ...x,
      descricao: r.descricao || x.descricao,
      valor: valorDoRascunho(r) || x.valor,
      competencia: r.competencia || x.competencia,
      vencimento: r.vencimento || x.vencimento,
      entidade: r.pessoa ? { id: r.pessoa.id, nome: r.pessoa.nome, tipo: x.entidadeTipo } : x.entidade,
      plano: r.plano?.id ?? x.plano,
      centro: r.centro?.id ?? x.centro,
      forma: r.forma?.id ?? x.forma,
      conta: contaOk || x.conta,
      pago: r.pago && podeBaixar ? "sim" : x.pago,
      dataPagamento: r.pago && r.data_pagamento ? r.data_pagamento : x.dataPagamento,
    }));
    // eslint-disable-next-line react-hooks/exhaustive-deps -- aplica o rascunho da IA uma vez, quando formas e contas chegam
  }, [formas.data, contas.data]);

  const forma = formasTipo.find((x) => x.id === f.forma) ?? (formas.data ?? []).find((x) => x.id === f.forma);
  const escolherForma = (fid: string) => {
    const fm = (formas.data ?? []).find((x) => x.id === fid);
    alterado.current = true;
    setTocou(true);
    setF((x) => ({ ...x, forma: fid, conta: fm?.conta_bancaria_id && contasLoja.some((c) => c.id === fm.conta_bancaria_id) ? fm.conta_bancaria_id : x.conta }));
  };

  const num0 = (v: string) => parseNum(v) || 0;
  const valor = num0(f.valor);
  const desconto = num0(f.desconto);
  const juros = num0(f.juros);
  const total = valor + juros - desconto;
  const qtd = Math.max(2, Math.min(120, Number(f.qtd) || 2));
  const geradas: Parcela[] = useMemo(() => {
    if (!f.parcelado || !f.vencimento || valor <= 0) return [];
    const v = dividir(valor, qtd);
    return v.map((x, i) => ({ vencimento: somaDias(f.vencimento, i * (Number(f.intervalo) || forma?.intervalo_dias || 30)), valor: n2(x) }));
  }, [f.parcelado, f.vencimento, f.intervalo, valor, qtd, forma?.intervalo_dias]);
  const parcelas = f.itens ?? geradas;
  // parcelas editadas à mão valem até o que as gera mudar; a troca de vista não as descarta
  useReiniciarNaTela(`${prefixo}:itens`, [f.valor, f.qtd, f.intervalo, f.vencimento, f.parcelado], () => setF((x) => (x.itens ? { ...x, itens: null } : x)));
  const somaParcelas = parcelas.reduce((s, p) => s + parseNum(p.valor), 0);

  const planosDoTipo = contasDoPlano(plano.data, tipo);
  const linhasOrc =
    tipo === "pagar" && can("financeiro.orcamento.ver") && total > 0
      ? (f.rateio.length ? f.rateio.map((r) => ({ plano: r.plano, parte: parseNum(r.percentual) / 100 })) : [{ plano: f.plano, parte: 1 }]).filter((x) => x.plano)
      : [];
  const verificacoes = useQueries({
    queries: linhasOrc.map((x) => ({
      queryKey: ["fin-orcamento-verificar", x.plano, f.competencia, total.toFixed(2), x.parte, id],
      queryFn: () =>
        api.call(
          api.client.GET("/financeiro/orcamento-despesas/verificar", {
            params: { query: { categoria_id: x.plano, competencia: f.competencia || undefined, valor: (total * x.parte).toFixed(2), ignorar_id: id } },
          }),
        ),
      staleTime: 15_000,
    })),
  });
  const avisosOrc = verificacoes.flatMap((v) => v.data?.avisos ?? []);
  const vaiPagar = !id && !f.parcelado && !f.recorrente && can("financeiro.baixar") && (f.pago === "sim" || (f.pago === "" && forma?.confirmacao_automatica === "sempre"));

  const preencherDoCodigo = (c: CodigoLido) => {
    alterado.current = true;
    setTocou(true);
    setF((x) => ({
      ...x,
      codigoBarras: c.codigo_barras,
      vencimento: c.vencimento || x.vencimento,
      valor: c.valor ? n2(c.valor) : x.valor,
      descricao: x.descricao.trim() ? x.descricao : c.banco ? `Boleto ${c.banco_nome}` : c.banco_nome ? `Conta de ${c.banco_nome.toLowerCase()}` : x.descricao,
    }));
  };

  const enviarFixa = useAcaoUnicaDaTela(`${prefixo}:salvar`, async (fixaBody: Schemas["ContaFixaInput"], liberarSaida?: () => void) => {
    await intencao({ tipo: "fixa", body: fixaBody }, (chave) =>
      api.call(api.client.POST("/financeiro/contas-fixas", { params: { header: cabecalhoIdempotencia(chave) }, body: fixaBody })),
    );
    toast("Conta fixa mensal criada");
    qc.invalidateQueries({ queryKey: [tipo] });
    qc.invalidateQueries({ queryKey: ["fin-fixas"] });
    setTocou(false);
    // a janela do motivo ou do código do gerente acabou de fechar: sem esperar, o «voltar» dela desfaz o endereço da conta salva
    await historicoAssentado();
    (liberarRef.fn ?? liberarSaida)?.();
    void nav({ to: "/financeiro/contas-a-pagar" });
  });

  const enviarLanc = useAcaoUnicaDaTela(
    `${prefixo}:salvar`,
    async (body: Schemas["LancamentoInput"], codigo_gerente?: string, liberarSaida?: () => void) => {
      const r = id
        ? await api.call(api.client.PUT(`${base}/{id}` as "/financeiro/contas-a-pagar/{id}", { params: { path: { id } }, body }))
        : await intencao(body, (chave) =>
            api.call(api.client.POST(base, { params: { header: cabecalhoIdempotencia(chave) }, body: { ...body, codigo_gerente } })),
          );
      motivoEnviado.corpo = undefined; // gravado: um lançamento igual depois deste pede o motivo de novo
      toast(id ? "Lançamento atualizado" : r.parcelas > 1 ? `${r.parcelas} parcelas criadas` : `Lançamento nº ${r.numero} criado`);
      qc.setQueryData([tipo, "detalhe", r.id], r);
      qc.invalidateQueries({ queryKey: [tipo] });
      qc.invalidateQueries({ queryKey: ["fin-contas"] });
      setTocou(false);
      await historicoAssentado();
      (liberarRef.fn ?? liberarSaida)?.();
      void nav({ to: `${ROTA[tipo]}/$id`, params: { id: r.id } });
    },
  );

  const salvando = enviarLanc.ocupado || enviarFixa.ocupado;
  const salvar = async (motivoExcecao?: string, liberarSaida?: () => void) => {
    if (salvando || (id && !versao)) return;
    if (liberarSaida) liberarRef.fn = liberarSaida;
    setErros({});
    try {
      // desenho `nova-conta`: lançamento mensal recorrente cria conta fixa mensal e gera a primeira parcela
      if (!id && tipo === "pagar" && f.recorrente && !f.parcelado) {
        const fixaBody: Schemas["ContaFixaInput"] = {
          descricao: f.descricao,
          valor: f.valor,
          desconto: f.desconto || undefined,
          juros: f.juros || undefined,
          pessoa_id: f.entidade && f.entidade.tipo !== "funcionario" ? f.entidade.id : undefined,
          funcionario_id: f.entidade && f.entidade.tipo === "funcionario" ? f.entidade.id : undefined,
          plano_conta_id: f.rateio.length ? undefined : f.plano || undefined,
          centro_custo_id: f.rateio.length ? undefined : f.centro || undefined,
          rateio: f.rateio.length ? f.rateio.map((r) => ({ plano_conta_id: r.plano, centro_custo_id: r.centro || undefined, percentual: r.percentual })) : undefined,
          competencia: f.competencia || undefined,
          competencia_fixa: !!f.competencia,
          forma_pagamento_id: f.forma,
          conta_bancaria_id: f.conta,
          intervalo: 1,
          unidade: "mes",
          proximo_vencimento: f.vencimento,
          gerar_dias_antes: 0,
          repeticao: "sempre",
          gerar_agora: true,
          observacao: f.obs || undefined,
        };
        await enviarFixa.executar(fixaBody, liberarSaida);
        return;
      }

      const body: Schemas["LancamentoInput"] = {
        versao,
        descricao: f.descricao,
        competencia: f.competencia,
        vencimento: f.vencimento,
        valor: f.valor,
        desconto: f.desconto || undefined,
        juros: f.juros || undefined,
        pessoa_id: f.entidade && f.entidade.tipo !== "funcionario" ? f.entidade.id : undefined,
        funcionario_id: f.entidade && f.entidade.tipo === "funcionario" ? f.entidade.id : undefined,
        plano_conta_id: f.rateio.length ? undefined : f.plano || undefined,
        centro_custo_id: f.rateio.length ? undefined : f.centro || undefined,
        rateio: f.rateio.length ? f.rateio.map((r) => ({ plano_conta_id: r.plano, centro_custo_id: r.centro || undefined, percentual: r.percentual })) : undefined,
        forma_pagamento_id: f.forma,
        conta_bancaria_id: f.conta,
        nfe: f.nfe || undefined,
        nfse: f.nfse || undefined,
        codigo_barras: tipo === "pagar" ? f.codigoBarras || undefined : undefined,
        observacao: f.obs || undefined,
        campos_extras: Object.keys(f.extras).length ? f.extras : undefined,
      };
      if (!id) {
        if (f.parcelado) body.parcelamento = f.itens ? { itens: f.itens } : { quantidade: qtd, intervalo_dias: Number(f.intervalo) || undefined };
        else if (f.pago) {
          body.pago = f.pago === "sim";
          if (f.pago === "sim") body.data_pagamento = f.dataPagamento;
        }
        if (vaiPagar && parseNum(f.tarifa) > 0) body.baixa = { tarifa: f.tarifa, ...classificacaoParaApi(classif, { juros: 0, desconto: 0, tarifa: parseNum(f.tarifa) }) };
      }
      const corpo = JSON.stringify(body);
      if (motivoExcecao) Object.assign(motivoEnviado, { corpo, motivo: motivoExcecao });
      body.orcamento_motivo = motivoExcecao || (!id && motivoEnviado.corpo === corpo ? motivoEnviado.motivo : undefined);
      if (id) {
        await enviarLanc.executar(body, undefined, liberarSaida);
      } else {
        await comGerente(async (codigo_gerente) => {
          await enviarLanc.executar(body, codigo_gerente, liberarSaida);
          return true;
        });
      }
    } catch (e) {
      if (recusaDefinitiva(e)) motivoEnviado.corpo = undefined;
      if (ehProblema(e, "orcamento_motivo_obrigatorio")) {
        setMotivo("");
        return;
      }
      const er = errosDe(e);
      setErros(er);
      aoErro?.(er);
      toast(er._ ?? MSG_CONFIRA_CAMPOS, "erro", acaoDoConflito(e));
      irParaErro();
    }
  };

  const rotulo = tipo === "pagar" ? "pagamento" : "recebimento";
  const quitado = l?.status === "confirmado" || (!!l && parseNum(l.valor_pago) > 0);
  const erroAtual = erroDoDetalhe(atual);

  return {
    me,
    can,
    plano,
    centros,
    formas,
    contas,
    tabelas,
    f,
    set,
    setF,
    erros,
    classif,
    setClassif,
    rateioAberto,
    setRateioAberto,
    salvando,
    gerenteNode,
    versao,
    tocou,
    erroAtual,
    atual,
    l,
    formasTipo,
    contasLoja,
    forma,
    escolherForma,
    valor,
    desconto,
    juros,
    total,
    qtd,
    parcelas,
    somaParcelas,
    planosDoTipo,
    motivo,
    setMotivo,
    avisosOrc,
    vaiPagar,
    preencherDoCodigo,
    registrarLiberarSaida: (fn: () => void) => {
      liberarRef.fn = fn;
    },
    salvar,
    rotulo,
    quitado,
  };
}
