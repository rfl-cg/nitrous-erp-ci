import { acaoDoConflito } from "../../lib/versao-edicao";
import { useLinhasComId } from "../../lib/useLinhasComId";
import { MSG_CONFIRA_CAMPOS } from "../../lib/erro";
import { somaDias } from "../../lib/datas";
import { ehProblema, type Schemas } from "@nitrous/api-client";
import { ArrowLeft, Plus, Trash } from "@phosphor-icons/react";
import { useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useSaidaSegura } from "../../lib/saida-segura";
import { useIrParaErro } from "../../lib/ir-para-erro";
import { useEffect, useMemo, useRef, useState } from "react";
import { brl } from "../../lib/format";
import { api, useCan, useMe } from "../../lib/session";
import { Field, Input, Modal, Select, Spinner, useToast, ThAcoes } from "../../ui/ui";
import { ErroApoio, ErroCarregar, erroDoDetalhe } from "../../ui/ErroCarregar";
import { CamposExtrasInputs } from "../estoque/comum";
import { CodigoBarrasCampo, type CodigoLido } from "./CodigoBarrasCampo";
import { ClassificacaoLinhas, classificacaoParaApi, classificacaoVazia, type Classificacao } from "./BaixaClassificacao";
import { contasDoPlano, dataBRd, EntidadeEscolhida, ENTIDADES, errosDe, FinTabs, hoje, n4, OQUE, RECEBIDO, ROTA, StatusSelo, TITULO, useFinContas, useFinFormas, useFinPlano, useFinTabelasRateio, type EntidadeSel, type EntidadeTipo, type Tipo } from "./comum";
import { useCentros } from "../../lib/listas-apoio";
import { n2, paraCentavos, parseNum } from "../../lib/numeros";
import { cabecalhoIdempotencia, useIntencao } from "../../lib/idempotencia";
import { lerRascunho, limparRascunho, valorDoRascunho, type RascunhoIA } from "./AdicionarIA";

type LinhaRateio = { plano: string; centro: string; percentual: string };
type Parcela = { vencimento: string; valor: string };

/** Mesma divisão do servidor: parcelas iguais e a diferença de centavos na última. */
function dividir(total: number, n: number): number[] {
  const base = Math.floor(paraCentavos(total) / n);
  const out = Array(n).fill(base / 100);
  out[n - 1] = (paraCentavos(total) - base * (n - 1)) / 100;
  return out;
}

type Estado = {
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

export function LancamentoForm({ tipo, id }: { tipo: Tipo; id?: string }) {
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const me = useMe();
  const can = useCan();
  const plano = useFinPlano();
  const centros = useCentros();
  const formas = useFinFormas();
  const contas = useFinContas();
  const tabelas = useFinTabelasRateio();
  const base = ROTA[tipo] as "/financeiro/contas-a-pagar";
  const [f, setF] = useState<Estado>({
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
  const [erros, setErros] = useState<Record<string, string>>({});
  const irParaErro = useIrParaErro();
  const [classif, setClassif] = useState<Classificacao>(classificacaoVazia);
  const [rateioAberto, setRateioAberto] = useState(false);
  const [salvando, setSalvando] = useState(false);
  const intencao = useIntencao();
  const [versao, setVersao] = useState<string>();
  const alterado = useRef(false);
  const [tocou, setTocou] = useState(false); // ROB-21: o `alterado` não re-renderiza; este alimenta o aviso de saída
  const saida = useSaidaSegura(tocou);
  const set = <K extends keyof Estado>(k: K, v: Estado[K]) => {
    alterado.current = true;
    setTocou(true);
    setF((x) => ({ ...x, [k]: v }));
  };

  const atual = useQuery({
    queryKey: [tipo, "detalhe", id],
    enabled: !!id,
    queryFn: () => api.call(api.client.GET(`${base}/{id}` as "/financeiro/contas-a-pagar/{id}", { params: { path: { id: id! } } })),
  });
  const l = atual.data;
  useEffect(() => {
    if (!l || alterado.current) return;
    setVersao(l.atualizado_em);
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
  }, [l]);

  // padrões de um lançamento novo: primeira forma disponível e a conta dela (ou a primeira da loja)
  const lojaId = me.data?.loja_atual?.id;
  const formasTipo = (formas.data ?? []).filter((x) => x.ativo && (x.disponivel_em === "pagar_receber" || x.disponivel_em === tipo));
  const contasLoja = (contas.data?.items ?? []).filter((c) => c.ativo && (!lojaId || c.loja_ids.includes(lojaId)));
  useEffect(() => {
    if (id || f.forma || formasTipo.length === 0) return;
    const fm = formasTipo[0];
    setF((x) => ({ ...x, forma: fm.id, conta: x.conta || fm.conta_bancaria_id || contasLoja[0]?.id || "" }));
    // eslint-disable-next-line react-hooks/exhaustive-deps -- forma padrão só quando chegam formas e contas; a escolha da pessoa não dispara de novo
  }, [formas.data, contas.data, id]);
  // as contas podem chegar depois das formas: preenche a conta assim que houver uma disponível
  useEffect(() => {
    if (id || f.conta || contasLoja.length === 0) return;
    const fm = formasTipo.find((x) => x.id === f.forma);
    const padrao = fm?.conta_bancaria_id && contasLoja.some((c) => c.id === fm.conta_bancaria_id) ? fm.conta_bancaria_id : contasLoja[0].id;
    setF((x) => (x.conta ? x : { ...x, conta: padrao }));
    // eslint-disable-next-line react-hooks/exhaustive-deps -- conta padrão só quando chegam formas, contas ou muda a forma; as listas derivadas mudam a cada render
  }, [contas.data, formas.data, f.forma, f.conta, id, lojaId]);
  useEffect(() => {
    if (!id && !f.vencimento) setF((x) => ({ ...x, vencimento: hoje() }));
  }, [id, f.vencimento]);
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

  // campo vazio conta como zero; sem isso o resumo mostrava R$ NaN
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
  useEffect(() => setF((x) => (x.itens ? { ...x, itens: null } : x)), [f.valor, f.qtd, f.intervalo, f.vencimento, f.parcelado]);
  const somaParcelas = parcelas.reduce((s, p) => s + parseNum(p.valor), 0);

  const planosDoTipo = contasDoPlano(plano.data, tipo);
  // FIN-08: faixa «já gasto X de Y» quando a conta a pagar passa de um orçamento (avisar ou parar); sem orçamento não aparece nada
  const [motivo, setMotivo] = useState<string | null>(null);
  const linhasOrc = tipo === "pagar" && can("financeiro.orcamento.ver") && total > 0 ? (f.rateio.length ? f.rateio.map((r) => ({ plano: r.plano, parte: parseNum(r.percentual) / 100 })) : [{ plano: f.plano, parte: 1 }]).filter((x) => x.plano) : [];
  const verificacoes = useQueries({
    queries: linhasOrc.map((x) => ({
      queryKey: ["fin-orcamento-verificar", x.plano, f.competencia, total.toFixed(2), x.parte, id],
      queryFn: () => api.call(api.client.GET("/financeiro/orcamento-despesas/verificar", { params: { query: { categoria_id: x.plano, competencia: f.competencia || undefined, valor: (total * x.parte).toFixed(2), ignorar_id: id } } })),
      staleTime: 15_000,
    })),
  });
  const avisosOrc = verificacoes.flatMap((v) => v.data?.avisos ?? []);
  const vaiPagar = !id && !f.parcelado && can("financeiro.baixar") && (f.pago === "sim" || (f.pago === "" && forma?.confirmacao_automatica === "sempre"));

  // FIN-03: o código lido preenche vencimento e valor (quando o código os traz) e dá nome ao lançamento se ainda não tem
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

  const salvar = async (motivoExcecao?: string) => {
    if (id && !versao) return;
    setErros({});
    setSalvando(true);
    try {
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
        orcamento_motivo: motivoExcecao || undefined,
      };
      if (!id) {
        if (f.parcelado) body.parcelamento = f.itens ? { itens: f.itens } : { quantidade: qtd, intervalo_dias: Number(f.intervalo) || undefined };
        else if (f.pago) {
          body.pago = f.pago === "sim";
          if (f.pago === "sim") body.data_pagamento = f.dataPagamento;
        }
        // YT-02: tarifa bancária do pagamento (só quando o lançamento já nasce pago), com a sua conta do plano
        if (vaiPagar && parseNum(f.tarifa) > 0) body.baixa = { tarifa: f.tarifa, ...classificacaoParaApi(classif, { juros: 0, desconto: 0, tarifa: parseNum(f.tarifa) }) };
      }
      const r = id
        ? await api.call(api.client.PUT(`${base}/{id}` as "/financeiro/contas-a-pagar/{id}", { params: { path: { id } }, body }))
        : await intencao(body, (chave) => api.call(api.client.POST(base, { params: { header: cabecalhoIdempotencia(chave) }, body })));
      toast(id ? "Lançamento atualizado" : r.parcelas > 1 ? `${r.parcelas} parcelas criadas` : `Lançamento nº ${r.numero} criado`);
      qc.setQueryData([tipo, "detalhe", r.id], r);
      qc.invalidateQueries({ queryKey: [tipo] });
      qc.invalidateQueries({ queryKey: ["fin-contas"] });
      saida.liberar();
      nav({ to: `${ROTA[tipo]}/$id`, params: { id: r.id } });
    } catch (e) {
      if (ehProblema(e, "orcamento_motivo_obrigatorio")) {
        setMotivo(""); // orçamento em «parar»: quem tem a exceção informa o motivo e salva de novo
        return;
      }
      const er = errosDe(e);
      setErros(er);
      toast(er._ ?? MSG_CONFIRA_CAMPOS, "erro", acaoDoConflito(e));
      irParaErro();
    } finally {
      setSalvando(false);
    }
  };

  if (id && (atual.isLoading || (l && !versao))) return <Spinner />;
  // sem isto a falha abria o formulário vazio, como se fosse um lançamento novo (TD-ERRO-LISTAS-d)
  if (id && erroDoDetalhe(atual)) return <ErroCarregar q={atual} oque="o lançamento" />;
  const rotulo = tipo === "pagar" ? "pagamento" : "recebimento";
  const entLabel = ENTIDADES.find((x) => x.value === f.entidadeTipo)?.label ?? "Pessoa";
  const quitado = l?.status === "confirmado" || (l && parseNum(l.valor_pago) > 0);

  return (
    <>
      {saida.node}
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">
            <Link to={ROTA[tipo]} className="back">
              <ArrowLeft className="ic" /> {TITULO[tipo]}
            </Link>{" "}
            › {id ? "Editar" : "Novo"}
          </div>
          <h1>{id ? `Editar ${rotulo}` : `Novo ${rotulo}`}</h1>
        </div>
      </div>
      <FinTabs />
      <div className="fin-form">
        <div>
          <section className="fsec reveal">
            <header>
              <h2>Informe os dados do {rotulo}</h2>
              <p>Descrição, data de competência e valor</p>
            </header>
            <div className="fgrid g4">
              <Field label={`Descrição do ${rotulo}`} req span={2} error={erros.descricao}>
                <Input value={f.descricao} onChange={(e) => set("descricao", e.target.value)} data-testid="lanc-descricao" />
              </Field>
              <Field label="Data de competência" req error={erros.competencia}>
                <Input type="date" value={f.competencia} onChange={(e) => set("competencia", e.target.value)} />
              </Field>
              <Field label="Valor (R$)" req error={erros.valor}>
                <Input inputMode="decimal" value={f.valor} onChange={(e) => set("valor", e.target.value)} placeholder="0,00" data-testid="lanc-valor" />
              </Field>
              {tipo === "pagar" && <CodigoBarrasCampo valor={f.codigoBarras} onChange={(v) => set("codigoBarras", v)} onLido={preencherDoCodigo} erro={erros.codigo_barras} lancamentoId={id} />}
            </div>
          </section>

          <section className="fsec reveal">
            <header>
              <h2>Escolha {tipo === "pagar" ? "o fornecedor" : "o cliente"} deste {rotulo}</h2>
              <p>Busque por nome, CPF ou CNPJ. Para outro tipo de cadastro, use o link ao lado.</p>
            </header>
            <div className="fgrid g4">
              <Field como="grupo" label={`Selecione ${f.entidadeTipo === "funcionario" ? "um funcionário" : `um ${entLabel.toLowerCase()}`}`} span={2} error={erros.pessoa_id ?? erros.funcionario_id}>
                <EntidadeEscolhida
                  tipo={f.entidadeTipo}
                  escolhida={f.entidade}
                  onPick={(p) => set("entidade", p)}
                  onLimpar={() => set("entidade", null)}
                  rotulo="Trocar"
                  espalhado
                />
              </Field>
              <div className="f">
                <span>Outro tipo de cadastro</span>
                <Select
                  value={f.entidadeTipo}
                  onChange={(e) => { set("entidadeTipo", e.target.value as EntidadeTipo); set("entidade", null); }}
                  options={ENTIDADES}
                  aria-label={tipo === "pagar" ? "Não é um fornecedor?" : "Não é um cliente?"}
                />
              </div>
            </div>
          </section>

          <section className="fsec reveal">
            <header>
              <h2>Classifique o lançamento</h2>
              <p>Plano de contas em que o valor entra e centro de custo a que pertence</p>
              <button className="btn hbtn" onClick={() => setRateioAberto(true)} data-testid="ratear">
                Ratear{f.rateio.length > 0 ? ` (${f.rateio.length})` : ""}
              </button>
            </header>
            {f.rateio.length === 0 ? (
              <div className="fgrid g4">
                <Field label="Plano de contas" req span={2} error={erros.plano_conta_id}>
                  <Select value={f.plano} onChange={(e) => set("plano", e.target.value)} placeholder="Escolha" options={planosDoTipo.map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))} data-testid="lanc-plano" />
                </Field>
                <Field label="Centro de custo" span={2} error={erros.centro_custo_id}>
                  <Select value={f.centro} onChange={(e) => set("centro", e.target.value)} placeholder="Nenhum" options={(centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} />
                </Field>
              </div>
            ) : (
              <div className="table-wrap">
                <table aria-label="Rateio do lançamento">
                  <thead>
                    <tr>
                      <th>Plano de contas</th>
                      <th>Centro de custo</th>
                      <th className="r">%</th>
                      <th className="r">Valor</th>
                    </tr>
                  </thead>
                  <tbody>
                    {f.rateio.map((r, i) => (
                      <tr key={i}>
                        <td>{plano.data?.find((p) => p.id === r.plano)?.nome}</td>
                        <td>{centros.data?.find((c) => c.id === r.centro)?.nome ?? <span className="muted">—</span>}</td>
                        <td className="r num">{n4(parseNum(r.percentual))}</td>
                        <td className="r num">{brl((valor * parseNum(r.percentual)) / 100)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
                {erros.rateio && <small className="err">{erros.rateio}</small>}
              </div>
            )}
            {avisosOrc.map((a) => (
              <div key={`${a.orcamento_id}-${a.mes}`} className={`orc-faixa${a.acao === "parar" ? " para" : ""}`} role="status" data-testid="orc-faixa">
                <p>
                  {a.mensagem}
                  {a.acao === "parar" ? (can("financeiro.orcamento.excecao") ? " Para salvar, informe o motivo da exceção." : " O orçamento está em «parar»: só quem tem a permissão de exceção salva.") : ""}
                </p>
              </div>
            ))}
          </section>

          <section className="fsec reveal">
            <header>
              <h2>Defina a forma de pagamento</h2>
              <p>Vencimento, forma de pagamento, conta bancária e parcelamento</p>
              {!id && (
                <div className="fin-seg hbtn" role="group" aria-label="Parcelamento">
                  <button aria-pressed={!f.parcelado} onClick={() => set("parcelado", false)}>
                    Único
                  </button>
                  <button aria-pressed={f.parcelado} onClick={() => set("parcelado", true)} data-testid="parcelado">
                    Parcelado
                  </button>
                </div>
              )}
            </header>
            <div className="fgrid g4">
              <Field label={f.parcelado ? "Vencimento da 1ª parcela" : "Vencimento"} req error={erros.vencimento}>
                <Input type="date" value={f.vencimento} onChange={(e) => set("vencimento", e.target.value)} data-testid="lanc-vencimento" />
              </Field>
              <Field label={tipo === "pagar" ? "Forma de pagamento" : "Forma de recebimento"} req error={erros.forma_pagamento_id}>
                <Select value={f.forma} onChange={(e) => escolherForma(e.target.value)} placeholder="Escolha" options={formasTipo.map((x) => ({ value: x.id, label: x.nome }))} data-testid="lanc-forma" />
              </Field>
              <Field label="Conta bancária" req error={erros.conta_bancaria_id}>
                <Select value={f.conta} onChange={(e) => set("conta", e.target.value)} placeholder="Escolha" options={contasLoja.map((c) => ({ value: c.id, label: c.nome }))} data-testid="lanc-conta" />
              </Field>
              {!id && !f.parcelado ? (
                <Field label={`${RECEBIDO[tipo]}?`} hint={forma?.confirmacao_automatica === "sempre" ? "Esta forma confirma sozinha" : undefined} error={erros.pago}>
                  <Select value={f.pago} onChange={(e) => set("pago", e.target.value as Estado["pago"])} options={[{ value: "nao", label: "Não" }, { value: "sim", label: "Sim" }]} placeholder={forma?.confirmacao_automatica === "sempre" ? "Sim (automático)" : "Não"} data-testid="lanc-pago" />
                </Field>
              ) : (
                <div />
              )}
              {!id && !f.parcelado && f.pago === "sim" && (
                <Field label={`Data do ${RECEBIDO[tipo].toLowerCase()}`} req error={erros.data_pagamento}>
                  <Input type="date" value={f.dataPagamento} onChange={(e) => set("dataPagamento", e.target.value)} />
                </Field>
              )}
              <Field label="Desconto (R$)" error={erros.desconto}>
                <Input inputMode="decimal" value={f.desconto} onChange={(e) => set("desconto", e.target.value)} placeholder="0,00" />
              </Field>
              <Field label="Juros (R$)" error={erros.juros}>
                <Input inputMode="decimal" value={f.juros} onChange={(e) => set("juros", e.target.value)} placeholder="0,00" />
              </Field>
              {vaiPagar && (
                <Field label="Tarifa bancária (R$)" hint={`Sai da conta além do valor; entra na DRE como tarifa`} error={erros.baixa || erros.tarifa}>
                  <Input inputMode="decimal" value={f.tarifa} onChange={(e) => set("tarifa", e.target.value)} placeholder="0,00" data-testid="lanc-tarifa" />
                </Field>
              )}
            </div>
            {vaiPagar && <ClassificacaoLinhas tipo={tipo} valores={{ juros: 0, desconto: 0, tarifa: parseNum(f.tarifa) }} valor={classif} onChange={setClassif} erros={erros} mostrar={["tarifa"]} />}
            {f.parcelado && (
              <div style={{ marginTop: 14 }}>
                <div className="fgrid g4">
                  <Field label="Número de parcelas" error={erros.parcelamento}>
                    <Input inputMode="numeric" value={f.qtd} onChange={(e) => set("qtd", e.target.value)} data-testid="parcelas-qtd" />
                  </Field>
                  <Field label="Intervalo (dias)">
                    <Input inputMode="numeric" value={f.intervalo} onChange={(e) => set("intervalo", e.target.value)} />
                  </Field>
                </div>
                {parcelas.length > 0 && (
                  <div className="table-wrap fin-parcelas" style={{ marginTop: 10 }}>
                    <table aria-label="Parcelas do lançamento" className="linhas-cartoes">
                      <thead>
                        <tr>
                          <th style={{ width: 70 }}>Parcela</th>
                          <th>Vencimento</th>
                          <th className="r">Valor</th>
                        </tr>
                      </thead>
                      <tbody>
                        {parcelas.map((p, i) => (
                          <tr key={i}>
                            <td className="mono nome" data-label="Parcela">
                              {i + 1}/{parcelas.length}
                            </td>
                            <td data-label="Vencimento">
                              <input type="date" value={p.vencimento} onChange={(e) => set("itens", parcelas.map((x, j) => (j === i ? { ...x, vencimento: e.target.value } : x)))} aria-label={`Vencimento da parcela ${i + 1}`} />
                            </td>
                            <td className="r" data-label="Valor">
                              <input inputMode="decimal" className="num" value={p.valor} onChange={(e) => set("itens", parcelas.map((x, j) => (j === i ? { ...x, valor: e.target.value } : x)))} aria-label={`Valor da parcela ${i + 1}`} style={{ textAlign: "right" }} />
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                    {Math.abs(somaParcelas - valor) > 0.004 && <small className="err">As parcelas somam {brl(somaParcelas)}, mas o valor é {brl(valor)}.</small>}
                  </div>
                )}
              </div>
            )}
          </section>

          <section className="fsec reveal">
            <header>
              <h2>Complementos</h2>
              <p>Nota fiscal, observação e campos extras</p>
            </header>
            <div className="fgrid g4">
              <Field label="NF-e">
                <Input value={f.nfe} onChange={(e) => set("nfe", e.target.value)} />
              </Field>
              {tipo === "receber" && (
                <Field label="NFS-e">
                  <Input value={f.nfse} onChange={(e) => set("nfse", e.target.value)} />
                </Field>
              )}
              <Field label={`Observação sobre este ${rotulo}`} span={4}>
                <Input value={f.obs} onChange={(e) => set("obs", e.target.value)} />
              </Field>
            </div>
            <CamposExtrasInputs entidade="lancamento" valores={f.extras} onChange={(v) => set("extras", v)} erros={erros} />
          </section>

          {/* UX-46: o plano de contas, o centro de custo, a forma e a conta que não carregaram, num aviso só antes de «Cadastrar»; o botão
              segue habilitado (hoje já grava sem eles, só o aviso é novo) */}
          <ErroApoio consultas={[[plano, OQUE.plano], [centros, OQUE.centros], [formas, OQUE.formas], [contas, OQUE.contas]]} />
          <div className="savebar">
            <Link to={ROTA[tipo]} className="btn ghost">
              Cancelar
            </Link>
            <button className="btn primary" onClick={() => salvar()} disabled={salvando} data-testid="salvar-lancamento">
              {id ? "Atualizar" : "Cadastrar"}
            </button>
          </div>
        </div>

        <aside className="fin-resumo reveal" aria-label="Confira o resumo">
          <h3>Confira o resumo</h3>
          <div className="total num">
            {brl(total)}
            {l ? <StatusSelo status={l.status} /> : <span className="status sit-laranja">Em aberto</span>}
          </div>
          <small className="muted">{tipo === "pagar" ? "Total a pagar" : "Total a receber"}</small>
          <dl>
            <dt>Valor</dt>
            <dd>{brl(valor)}</dd>
            {juros > 0 && (
              <>
                <dt>Juros</dt>
                <dd>+ {brl(juros)}</dd>
              </>
            )}
            {desconto > 0 && (
              <>
                <dt>Desconto</dt>
                <dd>− {brl(desconto)}</dd>
              </>
            )}
          </dl>
          <div className="sep" />
          <dl>
            <dt>Competência</dt>
            <dd>{dataBRd(f.competencia)}</dd>
            <dt>Vencimento</dt>
            <dd>{f.vencimento ? dataBRd(f.vencimento) : "a definir"}</dd>
            <dt>{quitado ? "Baixado até" : `${RECEBIDO[tipo]} em`}</dt>
            <dd>{l?.data_baixa ? dataBRd(l.data_baixa) : f.pago === "sim" ? dataBRd(f.dataPagamento) : `Não ${RECEBIDO[tipo].toLowerCase()}`}</dd>
          </dl>
          {f.parcelado && parcelas.length > 0 && (
            <>
              <div className="sep" />
              <small className="muted">
                {parcelas.length} parcelas · de {brl(Math.min(...parcelas.map((p) => parseNum(p.valor))))} a {brl(Math.max(...parcelas.map((p) => parseNum(p.valor))))}
              </small>
            </>
          )}
          {forma && (
            <>
              <div className="sep" />
              <dl>
                <dt>Forma</dt>
                <dd>{forma.nome}</dd>
                <dt>Conta</dt>
                <dd>{contasLoja.find((c) => c.id === f.conta)?.nome ?? "—"}</dd>
              </dl>
            </>
          )}
        </aside>
      </div>

      <Modal
        open={motivo !== null}
        onClose={() => setMotivo(null)}
        title="Orçamento estourado"
        footer={
          <>
            <button className="btn ghost" onClick={() => setMotivo(null)}>
              Cancelar
            </button>
            <button className="btn primary" disabled={salvando || !(motivo ?? "").trim()} onClick={async () => { const m = (motivo ?? "").trim(); setMotivo(null); await salvar(m); }} data-testid="orc-excecao-salvar">
              Salvar com exceção
            </button>
          </>
        }
      >
        <p>{avisosOrc.find((a) => a.acao === "parar")?.mensagem ?? "Este lançamento passa do orçamento da categoria, que está em «parar»."}</p>
        <Field label="Motivo da exceção" req hint="Fica registrado na auditoria do lançamento.">
          <Input value={motivo ?? ""} maxLength={300} onChange={(e) => setMotivo(e.target.value)} data-testid="orc-excecao-motivo" />
        </Field>
      </Modal>

      {rateioAberto && (
        <RateioModal
          tipo={tipo}
          valor={valor}
          inicial={f.rateio.length ? f.rateio : [{ plano: f.plano, centro: f.centro, percentual: "100,00" }]}
          consulta={tabelas}
          onClose={() => setRateioAberto(false)}
          onSave={(r) => (set("rateio", r), setRateioAberto(false))}
        />
      )}
    </>
  );
}

function RateioModal({ tipo, valor, inicial, consulta, onClose, onSave }: { tipo: Tipo; valor: number; inicial: LinhaRateio[]; consulta: ReturnType<typeof useFinTabelasRateio>; onClose: () => void; onSave: (r: LinhaRateio[]) => void }) {
  const plano = useFinPlano();
  const centros = useCentros();
  const tabelas = (consulta.data ?? []).filter((t) => t.ativo && (t.disponivel_em === "pagar_receber" || t.disponivel_em === tipo));
  const [linhas, setLinhas] = useState<LinhaRateio[]>(inicial);
  const idsLinhas = useLinhasComId();
  const soma = linhas.reduce((s, r) => s + parseNum(r.percentual), 0);
  const restante = 100 - soma;
  const set = (i: number, k: keyof LinhaRateio, v: string) => setLinhas(linhas.map((r, j) => (j === i ? { ...r, [k]: v } : r)));
  const ok = Math.abs(restante) < 0.0001 && linhas.length > 0 && linhas.every((r) => r.plano);
  return (
    <Modal
      open
      wide
      onClose={onClose}
      title="Ratear o lançamento"
      footer={
        <>
          <button className="btn ghost" onClick={() => onSave([])}>
            Remover rateio
          </button>
          <button className="btn ghost" onClick={onClose}>
            Cancelar
          </button>
          <button className="btn primary" disabled={!ok} onClick={() => onSave(linhas)} data-testid="aplicar-rateio">
            Aplicar rateio
          </button>
        </>
      }
    >
      {tabelas.length > 0 && (
        <Field label="Usar uma tabela de rateio">
          <Select
            value=""
            placeholder="Escolha uma tabela pronta"
            onChange={(e) => {
              const t = tabelas.find((x) => x.id === e.target.value);
              if (t) setLinhas(t.itens.map((i) => ({ plano: i.plano_conta_id, centro: i.centro_custo_id ?? "", percentual: n4(parseNum(i.percentual)) })));
            }}
            options={tabelas.map((t) => ({ value: t.id, label: t.nome }))}
          />
        </Field>
      )}
      <ErroApoio consultas={[[consulta, OQUE.rateio], [plano, OQUE.plano], [centros, OQUE.centros]]} />
      <div className="table-wrap fin-tabela-rateio" style={{ marginTop: 10 }}>
        <table aria-label="Linhas do rateio" className="linhas-cartoes">
          <thead>
            <tr>
              <th>Plano de contas</th>
              <th>Centro de custo</th>
              <th className="r" style={{ width: 110 }}>
                %
              </th>
              <th className="r" style={{ width: 110 }}>
                Valor
              </th>
              <ThAcoes style={{ width: 40 }} rotulo="Remover" />
            </tr>
          </thead>
          <tbody>
            {linhas.map((r, i) => (
              <tr key={idsLinhas.chave(i)}>
                <td className="nome" data-label="Plano de contas">
                  <select value={r.plano} onChange={(e) => set(i, "plano", e.target.value)} aria-label={`Plano de contas da linha ${i + 1}`}>
                    <option value="">Escolha</option>
                    {contasDoPlano(plano.data, tipo).map((p) => (
                      <option key={p.id} value={p.id}>
                        {p.codigo} - {p.nome}
                      </option>
                    ))}
                  </select>
                </td>
                <td data-label="Centro de custo">
                  <select value={r.centro} onChange={(e) => set(i, "centro", e.target.value)} aria-label={`Centro de custo da linha ${i + 1}`}>
                    <option value="">Nenhum</option>
                    {(centros.data ?? []).map((c) => (
                      <option key={c.id} value={c.id}>
                        {c.nome}
                      </option>
                    ))}
                  </select>
                </td>
                <td data-label="%">
                  <input inputMode="decimal" value={r.percentual} onChange={(e) => set(i, "percentual", e.target.value)} style={{ textAlign: "right" }} aria-label={`Porcentagem da linha ${i + 1}`} />
                </td>
                <td className="r num" data-label="Valor">{brl((valor * parseNum(r.percentual)) / 100)}</td>
                <td>
                  <button className="icon-btn" onClick={() => setLinhas(idsLinhas.remover(linhas, i))} aria-label={`Remover linha ${i + 1}`}>
                    <Trash className="ic" />
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <div className="addrow" style={{ justifyContent: "space-between" }}>
        <button className="btn" onClick={() => setLinhas([...linhas, { plano: "", centro: "", percentual: restante > 0 ? n4(restante) : "" }])}>
          <Plus className="ic" />
          Adicionar plano de contas
        </button>
        <span className="num">
          Total rateado <b>{n4(soma)}%</b> · Restante <b className={Math.abs(restante) > 0.0001 ? "fin-neg" : ""}>{n4(restante)}%</b>
        </span>
      </div>
    </Modal>
  );
}
