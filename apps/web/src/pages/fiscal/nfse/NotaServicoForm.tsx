import { msgFixa, msgErroSimples, msgCampos } from "../../../lib/erro";
import { CidadeInput } from "../../../ui/CidadeInput";
import { acaoConflitoDeEdicao } from "../../../lib/versao-edicao";
import { useIrParaErro } from "../../../lib/ir-para-erro";
import { useSaidaSegura } from "../../../lib/saida-segura";
import { ApiError } from "@nitrous/api-client";
import { ArrowLeft, PencilSimple, Trash } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useEffect, useMemo, useRef, useState } from "react";
import { brl, digits, docAlfa, formatDoc, iniciais } from "../../../lib/format";
import { dadosDaParte, enderecoPrincipal } from "../../../lib/pessoa";
import { api, useCan, useLojaDaTela } from "../../../lib/session";
import { buscarClientesCadastro } from "../../../lib/listas-apoio";
import { decimalApi, virgula } from "../../../lib/numeros";
import { Empty, Field, Input, Select, Spinner, Switch, useConfirm, useToast, Textarea } from "../../../ui/ui";
import { ErroApoio, ErroCarregar, erroDoDetalhe } from "../../../ui/ErroCarregar";
import { OQUE } from "../../../lib/nomes-apoio";
import { BuscaSelect } from "../../itens/comum";
import { UFS } from "../../../lib/uf";
import { EscolhaIBSCBS } from "./EscolhaIBSCBS";
import { obraParaEnvio, ObraCampos, obraVazia, type Obra } from "./ObraCampos";
import { useDuplicidade } from "../../cadastros/PessoaEtapas";
import { useParteAuto } from "../../../lib/useParteAuto";
import { CnpjStatus, JaCadastrado } from "../../../ui/CnpjStatus";
import { enviaIBSCBS, IMUNIDADES, NATUREZAS_NFSE, paraInputDataHora, useAtividades, useConfigNFSe, ErroAtividades, type NotaServico, type NotaServicoInput, type TomadorServico } from "./comum";

type Imp = { aliquota: string; valor: string };
const IMPOSTOS = ["ir", "csll", "cofins", "pis", "inss"] as const;
type ChaveImp = (typeof IMPOSTOS)[number];
const ROTULO: Record<ChaveImp, string> = { ir: "IR", csll: "CSLL", cofins: "COFINS", pis: "PIS", inss: "INSS" };
const impVazio = (): Record<ChaveImp, Imp> => ({ ir: { aliquota: "", valor: "" }, csll: { aliquota: "", valor: "" }, cofins: { aliquota: "", valor: "" }, pis: { aliquota: "", valor: "" }, inss: { aliquota: "", valor: "" } });
const tomVazio = (): TomadorServico => ({ documento: "", nome: "", im: "", cep: "", logradouro: "", numero: "", complemento: "", bairro: "", cidade: "", uf: "", codigo_municipio: "", telefone: "", email: "" });
const dec = decimalApi;
const zero = (s?: string | null) => !s || Number(s) === 0;

export function NotaServicoForm({ id }: { id?: string }) {
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node: nodeConfirm } = useConfirm();
  const can = useCan();
  const loja = useLojaDaTela(); // a loja em que a nota foi aberta, mesmo que outra aba troque a sessão
  const config = useConfigNFSe(loja || undefined, { enabled: !!loja });
  const atividades = useAtividades();
  const existente = useQuery({ queryKey: ["nfse-nota", id], enabled: !!id, queryFn: () => api.call(api.client.GET("/fiscal/nfse/{id}", { params: { path: { id: id! } } })) });

  const [numero, setNumero] = useState("");
  const [natureza, setNatureza] = useState("");
  const [emissao, setEmissao] = useState(paraInputDataHora());
  const [competencia, setCompetencia] = useState("");
  // PIS e Cofins deixaram de existir em 2027 (LC 214/2025): o corte é a competência, como no servidor.
  const semPisCofins = (competencia || emissao).slice(0, 4) >= "2027";
  const rotuloDescontar = `Descontar impostos do valor total (${semPisCofins ? "o ISS retido é descontado" : "PIS, COFINS e o ISS retido são descontados"} do total)`;
  const [incidencia, setIncidencia] = useState("");
  const [incidenciaNome, setIncidenciaNome] = useState("");
  const [localOn, setLocalOn] = useState(false);
  const [prestacao, setPrestacao] = useState("");
  const [tom, setTom] = useState<TomadorServico>(tomVazio());
  const [editTom, setEditTom] = useState(true);
  const [atividadeId, setAtividadeId] = useState("");
  const [descricao, setDescricao] = useState("");
  const [codTrib, setCodTrib] = useState("");
  const [codMun, setCodMun] = useState("");
  const [nbs, setNbs] = useState("");
  const [ibsInd, setIbsInd] = useState("");
  const [ibsClass, setIbsClass] = useState("");
  const [cnae, setCnae] = useState("");
  const [descAtiv, setDescAtiv] = useState("");
  const [imunidade, setImunidade] = useState("");
  const [processo, setProcesso] = useState("");
  const [valor, setValor] = useState("");
  const [deducoes, setDeducoes] = useState("");
  const [descontos, setDescontos] = useState("");
  const [aliquota, setAliquota] = useState("");
  const [retido, setRetido] = useState(false);
  const [imp, setImp] = useState(impVazio());
  const [descontar, setDescontar] = useState(true);
  const [info, setInfo] = useState("");
  const [obra, setObra] = useState<Obra>(obraVazia());
  const [obraAceita, setObraAceita] = useState(false);
  const [erros, setErros] = useState<Record<string, string>>({});
  const irParaErro = useIrParaErro();
  const [salvando, setSalvando] = useState(false);
  const [calc, setCalc] = useState<NotaServico | null>(null);
  const [versao, setVersao] = useState<string>();
  const [carregado, setCarregado] = useState(!id);
  // ROB-56: sujo = alguém digitou/escolheu algo (onInput da tela e os controles sem «input»: tomador, atividade, interruptores); o preenchimento da nota carregada não conta
  const [tocou, setTocou] = useState(false);
  const saida = useSaidaSegura(tocou);

  // Nota existente: preenche a tela uma vez.
  useEffect(() => {
    const n = existente.data;
    if (!n || carregado) return;
    setNumero(String(n.numero));
    setNatureza(n.natureza);
    setEmissao(paraInputDataHora(n.emissao));
    setCompetencia(n.competencia);
    setIncidencia(n.municipio_incidencia);
    setIncidenciaNome(n.municipio_incidencia_nome);
    setLocalOn(n.local_prestacao);
    setPrestacao(n.municipio_prestacao);
    if (n.tomador) (setTom({ ...tomVazio(), ...n.tomador }), setEditTom(!n.tomador.pessoa_id));
    if (n.tomador?.pessoa_id) {
      const { pessoa_id: _, ...dados } = n.tomador;
      parteTom.escolher(dados);
    }
    setAtividadeId(n.atividade_id ?? "");
    setDescricao(n.descricao);
    setCodTrib(n.codigo_tributacao);
    setCodMun(n.codigo_municipal);
    setNbs(n.nbs);
    setIbsInd(n.ibscbs_ind_op);
    setIbsClass(n.ibscbs_class_trib);
    setCnae(n.cnae);
    setDescAtiv(n.atividade_descricao);
    setImunidade(n.tipo_imunidade ? String(n.tipo_imunidade) : "");
    setProcesso(n.processo_suspensao);
    setValor(n.valor_servicos);
    setDeducoes(zero(n.deducoes) ? "" : n.deducoes);
    setDescontos(zero(n.descontos) ? "" : n.descontos);
    setAliquota(n.aliquota_iss);
    setRetido(n.iss_retido);
    const novo = impVazio();
    for (const k of IMPOSTOS) {
      const i = n.impostos[k];
      novo[k] = { aliquota: i?.aliquota && !zero(i.aliquota) ? i.aliquota : "", valor: !i?.aliquota || zero(i.aliquota) ? (zero(i?.valor) ? "" : (i?.valor ?? "")) : "" };
    }
    setImp(novo);
    setDescontar(n.descontar_impostos);
    setInfo(n.informacoes);
    if (n.obra) setObra(obraVazia(n.obra));
    setObraAceita(!!n.obra_aceita);
    setVersao(n.atualizado_em);
    setCarregado(true);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- copia o rascunho uma vez (`carregado`); a consulta é recriada a cada desenho
  }, [existente.data, carregado]);

  // Nota nova: natureza padrão da configuração da loja.
  useEffect(() => {
    if (id || natureza || !config.data) return;
    setNatureza(config.data.natureza);
  }, [config.data, id, natureza]);

  const entrada: NotaServicoInput = useMemo(() => {
    const t: TomadorServico | undefined = tom.documento || tom.nome || tom.logradouro || tom.pessoa_id ? { ...tom, documento: docAlfa(tom.documento), cep: digits(tom.cep ?? ""), codigo_municipio: digits(tom.codigo_municipio ?? "") } : undefined;
    const impostos = Object.fromEntries(IMPOSTOS.map((k) => [k, { aliquota: dec(imp[k].aliquota), valor: dec(imp[k].valor) }])) as NotaServicoInput["impostos"];
    return {
      numero: numero ? Number(numero) : undefined,
      natureza,
      emissao,
      competencia: competencia || undefined,
      municipio_incidencia: digits(incidencia) || undefined,
      municipio_incidencia_nome: incidenciaNome || undefined,
      local_prestacao: localOn,
      municipio_prestacao: localOn ? digits(prestacao) : undefined,
      tomador: t,
      atividade_id: atividadeId || undefined,
      descricao,
      codigo_tributacao: digits(codTrib),
      codigo_municipal: digits(codMun),
      nbs: digits(nbs),
      ibscbs_ind_op: ibsInd || undefined,
      ibscbs_class_trib: ibsClass || undefined,
      cnae: digits(cnae),
      atividade_descricao: descAtiv,
      tipo_imunidade: natureza === "imune" && imunidade ? Number(imunidade) : undefined,
      processo_suspensao: natureza.startsWith("susp_") ? processo : undefined,
      valor_servicos: dec(valor || "0"),
      deducoes: dec(deducoes),
      descontos: dec(descontos),
      aliquota_iss: dec(aliquota) || undefined,
      iss_retido: retido,
      impostos,
      descontar_impostos: descontar,
      informacoes: info,
      obra: obraAceita ? obraParaEnvio(obra) : undefined,
    };
  }, [obra, obraAceita, numero, natureza, emissao, competencia, incidencia, incidenciaNome, localOn, prestacao, tom, atividadeId, descricao, codTrib, codMun, nbs, ibsInd, ibsClass, cnae, descAtiv, imunidade, processo, valor, deducoes, descontos, aliquota, retido, imp, descontar, info]);

  // Totais e avisos calculados no servidor (fonte da verdade), com pequeno atraso.
  const seq = useRef(0);
  useEffect(() => {
    if (!natureza || !carregado) return;
    const n = ++seq.current;
    const t = setTimeout(() => {
      api
        .call(api.client.POST("/fiscal/nfse/calcular", { body: { ...entrada, loja_id: existente.data?.loja_id ?? (loja || undefined) } }))
        .then((r) => n === seq.current && (setCalc(r), setObraAceita(!!r.obra_aceita)))
        .catch(() => n === seq.current && setCalc(null));
    }, 400);
    return () => clearTimeout(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- recalcula só quando muda a entrada (que já reúne a natureza)
  }, [entrada, carregado, loja]);

  // CNPJ e CEP do tomador se consultam sozinhos (CNPJ-62); quem já é cliente pode ser escolhido
  const parteTom = useParteAuto<TomadorServico>(tom, (m) => setTom((a) => ({ ...a, ...m })), { soltar: { pessoa_id: undefined } });
  const jaCliente = useDuplicidade("clientes", tom.documento, !tom.pessoa_id && editTom).duplicado;
  const escolherCliente = async (p: { id: string }) => {
    setTocou(true);
    try {
      const x = await api.call(api.client.GET("/clientes/{id}", { params: { path: { id: p.id } } }));
      const parte = dadosDaParte(x, enderecoPrincipal(x.enderecos));
      parteTom.escolher(parte);
      setTom({
        ...tomVazio(),
        ...parte,
        pessoa_id: x.id,
      });
      setEditTom(false);
    } catch (e) {
      toast(msgFixa(e, "Não foi possível carregar o cadastro."), "erro");
    }
  };
  const t = (k: keyof TomadorServico, v: string) => setTom({ ...tom, [k]: v });

  const escolherAtividade = (aid: string) => {
    setTocou(true);
    setAtividadeId(aid);
    const a = (atividades.data ?? []).find((x) => x.id === aid);
    if (!a) return;
    setCodTrib(a.codigo_tributacao);
    setCodMun(a.codigo_municipal);
    setNbs(a.nbs);
    setIbsInd(a.ibscbs_ind_op);
    setIbsClass(a.ibscbs_class_trib);
    setCnae(a.cnae);
    setDescAtiv(a.descricao);
    if (!zero(a.aliquota_iss)) setAliquota(a.aliquota_iss);
  };

  const salvar = async (emitir = false) => {
    // Emitir a substituta cancela a original: pergunta antes, como na tela da nota.
    const original = existente.data?.substitui;
    if (emitir && original && !(await confirm("Emitir a nota substituta?", `Ao autorizar, a Sefin cancela a NFS-e nº ${original.numero_nfse || original.numero}.`, "Emitir e substituir"))) return;
    setSalvando(true);
    setErros({});
    try {
      const n = id
        ? await api.call(api.client.PUT("/fiscal/nfse/{id}", { params: { path: { id } }, body: { ...entrada, versao } }))
        : await api.call(api.client.POST("/fiscal/nfse", { body: entrada }));
      qc.invalidateQueries({ queryKey: ["nfse-notas"] });
      qc.invalidateQueries({ queryKey: ["nfse-nota", n.id] });
      qc.invalidateQueries({ queryKey: ["nfse-config"] });
      if (emitir) {
        try {
          const r = await api.call(api.client.POST("/fiscal/nfse/{id}/emitir", { params: { path: { id: n.id } } }));
          qc.invalidateQueries({ queryKey: ["nfse-nota", n.id] });
          toast(r.status === "aprovada" ? `NFS-e nº ${r.numero} emitida` : `NFS-e nº ${r.numero}: ${r.motivo || "veja os detalhes da nota"}`, r.status === "aprovada" ? undefined : "erro");
        } catch (e) {
          toast(`Rascunho salvo, mas não emitido: ${msgErroSimples(e, "tente novamente na nota")}`, "erro");
        }
      } else toast(id ? `NFS-e nº ${n.numero} atualizada` : `Rascunho da NFS-e nº ${n.numero} criado`);
      saida.liberar();
      nav({ to: "/fiscal/nfse/$id", params: { id: n.id } });
    } catch (e) {
      if (e instanceof ApiError) {
        setErros(e.fields);
        toast(msgCampos(e), "erro", acaoConflitoDeEdicao(e));
        irParaErro();
      } else toast("Não foi possível salvar agora.", "erro");
    } finally {
      setSalvando(false);
    }
  };

  if (id && existente.isLoading) return <Spinner />;
  if (id && erroDoDetalhe(existente)) return <ErroCarregar q={existente} oque="a NFS-e" />;
  if (id && existente.data && !existente.data.editavel)
    return <Empty title="Esta NFS-e já foi enviada e não pode ser editada." text="Para alterar, cancele a nota e emita outra, ou duplique-a." action={<Link to="/fiscal/nfse/$id" params={{ id }} className="btn">Ver a nota</Link>} />;

  const tot = calc?.totais;
  const proximo = (config.data?.ultimo ?? 0) + 1;
  const e = (k: string) => erros[k];
  const avisos = calc?.avisos ?? [];
  // O cálculo não conhece a venda de origem: os avisos da nota gravada valem enquanto a competência continuar de 2027.
  const informativos = [...new Set([...(calc?.informativos ?? []), ...(semPisCofins ? (existente.data?.informativos ?? []) : [])])];

  return (
    <section className="view-form" onInput={() => setTocou(true)}>
      {saida.node}
      {nodeConfirm}
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to="/fiscal/nfse" className="back">
              <ArrowLeft className="ic sm" /> Notas de serviços
            </Link>
          </div>
          <h1>{id ? "Editar NFS-e" : "Nova NFS-e"}</h1>
        </div>
      </div>
      {/* UX-51: a configuração da NFS-e dá o próximo RPS, a natureza e as pendências da loja */}
      <ErroApoio consultas={[[config, OQUE.configNFSe]]} />
      <div className="form-body" style={{ marginTop: 20, maxWidth: 1100 }}>
        {existente.data?.substitui && (
          <div className="note reveal" data-testid="form-substitui">
            Esta nota substitui a NFS-e nº {existente.data.substitui.numero_nfse || existente.data.substitui.numero}. Ao emitir, a Sefin cancela a original.
          </div>
        )}
        {config.data && config.data.pendencias.length > 0 && (
          <div className="note warn fis-aviso reveal">
            <b>A emissão desta loja ainda não está pronta</b>
            <ul>
              {config.data.pendencias.map((p) => (
                <li key={p}>{p}</li>
              ))}
            </ul>
            <Link to="/fiscal/nfse/configuracoes" className="btn" style={{ alignSelf: "flex-start", marginTop: 6 }}>
              Configurar a emissão
            </Link>
          </div>
        )}
        <section className="fsec reveal">
          <header>
            <h2>Dados gerais</h2>
            <p>RPS, natureza da operação e data de emissão.</p>
          </header>
          <div className="fgrid g4">
            <Field label={`Nº RPS · série ${config.data?.serie ?? ""}`} hint={id ? undefined : `Vazio = próximo (${proximo})`} error={e("numero")}>
              <Input className="num" value={numero} placeholder={String(proximo)} onChange={(ev) => setNumero(digits(ev.target.value))} aria-label="Número do RPS" data-testid="nfse-numero" />
            </Field>
            <Field label="Natureza da operação" req span={2} error={e("natureza")}>
              <Select value={natureza} onChange={(ev) => setNatureza(ev.target.value)} placeholder="Selecione a natureza" options={NATUREZAS_NFSE} aria-label="Natureza da operação" data-testid="nfse-natureza" />
            </Field>
            <Field label="Data e hora de emissão" req error={e("emissao")}>
              <Input type="datetime-local" value={emissao} onChange={(ev) => setEmissao(ev.target.value)} aria-label="Data e hora de emissão" />
            </Field>
            <Field label="Município da incidência de ISSQN" span={2} hint={`Vazio = o da loja (${config.data?.empresa.cidade ?? "—"})`} error={e("municipio_incidencia_nome")}>
              <Input value={incidenciaNome} placeholder={config.data?.empresa.cidade} onChange={(ev) => setIncidenciaNome(ev.target.value)} aria-label="Município da incidência" />
            </Field>
            <Field label="Código IBGE da incidência" hint="7 números" error={e("municipio_incidencia")}>
              <Input className="num" value={incidencia} placeholder={config.data?.empresa.codigo_municipio} onChange={(ev) => setIncidencia(digits(ev.target.value, 7))} aria-label="Código IBGE da incidência" />
            </Field>
            <Field label="Competência" hint="Início da prestação; vazio = a data de emissão" error={e("competencia")}>
              <Input type="date" value={competencia} onChange={(ev) => setCompetencia(ev.target.value)} aria-label="Competência" />
            </Field>
          </div>
          {natureza === "imune" && (
            <div className="fgrid g4" style={{ marginTop: 12 }}>
              <Field label="Tipo de imunidade" req span={4} error={e("tipo_imunidade")}>
                <Select value={imunidade} onChange={(ev) => setImunidade(ev.target.value)} placeholder="Selecione o tipo" options={IMUNIDADES} aria-label="Tipo de imunidade" />
              </Field>
            </div>
          )}
          {natureza.startsWith("susp_") && (
            <div className="fgrid g4" style={{ marginTop: 12 }}>
              <Field label="Número do processo" req span={2} error={e("processo_suspensao")}>
                <Input value={processo} onChange={(ev) => setProcesso(ev.target.value)} aria-label="Número do processo" />
              </Field>
            </div>
          )}
          <div style={{ marginTop: 12 }}>
            <label className="sw-label">
              <Switch checked={localOn} onChange={(v) => (setTocou(true), setLocalOn(v))} label="Informar local da prestação do serviço" />
              Informar local da prestação do serviço
            </label>
            {localOn && (
              <div className="fgrid g4" style={{ marginTop: 10 }}>
                <Field label="Código IBGE do município da prestação" hint="7 números" error={e("municipio_prestacao")}>
                  <Input className="num" value={prestacao} onChange={(ev) => setPrestacao(digits(ev.target.value, 7))} aria-label="Código IBGE da prestação" />
                </Field>
              </div>
            )}
          </div>
        </section>

        <section className="fsec reveal">
          <header>
            <h2>Tomador da NFS-e</h2>
            <p>Busque um cliente ou preencha manualmente. É possível emitir sem identificar o tomador, exceto com ISS retido.</p>
          </header>
          <div className="addrow" style={{ marginTop: 0 }}>
            <BuscaSelect<{ id: string; nome: string; documento?: string }>
              label="Buscar cliente"
              placeholder="Cliente: digite nome, CPF ou CNPJ"
              buscar={(q, sinal) => buscarClientesCadastro(q, sinal).then((r) => r.map((p) => ({ id: p.id, nome: p.nome, documento: p.documento })))}
              render={(p) => (
                <>
                  {p.nome}
                  <small>{formatDoc(p.documento)}</small>
                </>
              )}
              onPick={escolherCliente}
            />
          </div>
          {tom.pessoa_id && !editTom ? (
            <div className="fis-dest-resumo" style={{ marginTop: 12 }}>
              <span className="av">{iniciais(tom.nome ?? "")}</span>
              <div style={{ flex: 1 }}>
                <b>{tom.nome}</b>
                <small>{formatDoc(tom.documento)}</small>
                <small>{[tom.logradouro, tom.numero, tom.bairro, tom.cidade, tom.uf].filter(Boolean).join(", ")}</small>
              </div>
              <button className="btn" onClick={() => setEditTom(true)}>
                <PencilSimple className="ic" />
                Editar
              </button>
              <button className="icon-btn" onClick={() => (setTocou(true), parteTom.reiniciar(), setTom(tomVazio()), setEditTom(true))} aria-label="Limpar tomador">
                <Trash className="ic" />
              </button>
            </div>
          ) : (
            <div className="fgrid g4" style={{ marginTop: 12 }}>
              <Field como="div" label="CPF ou CNPJ" error={e("tomador.documento")}>
                <Input kind="cpfcnpj" value={tom.documento} onChange={(ev) => (t("documento", ev.target.value), parteTom.digitarDocumento(ev.target.value))} aria-label="CPF ou CNPJ do tomador" data-testid="tomador-documento" />
                <CnpjStatus estado={parteTom.estado} onBuscarDeNovo={parteTom.buscarDeNovo} />
                {jaCliente && !tom.pessoa_id && <JaCadastrado papel="cliente" nome={jaCliente.nome} onUsar={() => void escolherCliente({ id: jaCliente.id })} />}
              </Field>
              <Field label="Razão social ou nome" span={2} error={e("tomador.nome")}>
                <Input value={tom.nome} onChange={(ev) => t("nome", ev.target.value)} aria-label="Razão social do tomador" data-testid="tomador-nome" />
              </Field>
              <Field label="Inscrição municipal">
                <Input value={tom.im} onChange={(ev) => t("im", ev.target.value)} aria-label="Inscrição municipal do tomador" />
              </Field>
              <Field label="CEP" error={e("tomador.cep")}>
                <Input kind="cep" value={tom.cep} onChange={(ev) => (t("cep", ev.target.value), parteTom.digitarCEP(ev.target.value))} aria-label="CEP" />
              </Field>
              <Field label="Logradouro" span={2}>
                <Input value={tom.logradouro} onChange={(ev) => t("logradouro", ev.target.value)} aria-label="Logradouro" />
              </Field>
              <Field label="Número">
                <Input value={tom.numero} onChange={(ev) => t("numero", ev.target.value)} aria-label="Número do endereço" />
              </Field>
              <Field label="Complemento">
                <Input value={tom.complemento} onChange={(ev) => t("complemento", ev.target.value)} aria-label="Complemento" />
              </Field>
              <Field label="Bairro">
                <Input value={tom.bairro} onChange={(ev) => t("bairro", ev.target.value)} aria-label="Bairro" />
              </Field>
              <Field label="Cidade">
                <CidadeInput value={tom.cidade ?? ""} uf={tom.uf} aria-label="Cidade" aoTexto={(v) => setTom({ ...tom, cidade: v, codigo_municipio: "" })} aoEscolher={(m) => setTom({ ...tom, cidade: m.nome, uf: m.uf, codigo_municipio: m.codigo })} />
              </Field>
              <Field label="Estado" error={e("tomador.uf")}>
                <Select value={tom.uf ?? ""} onChange={(ev) => t("uf", ev.target.value)} placeholder="UF" options={UFS.map((u) => ({ value: u, label: u }))} aria-label="Estado" />
              </Field>
              <Field label="Código IBGE do município" hint="7 números" error={e("tomador.codigo_municipio")}>
                <Input className="num" value={tom.codigo_municipio} onChange={(ev) => t("codigo_municipio", digits(ev.target.value, 7))} aria-label="Código IBGE do município do tomador" />
              </Field>
              <Field label="Telefone">
                <Input kind="telefone" value={tom.telefone} onChange={(ev) => t("telefone", ev.target.value)} aria-label="Telefone" />
              </Field>
              <Field label="E-mail" span={2} error={e("tomador.email")}>
                <Input kind="email" value={tom.email} onChange={(ev) => t("email", ev.target.value)} aria-label="E-mail" />
              </Field>
            </div>
          )}
        </section>

        <section className="fsec reveal">
          <header>
            <h2>Serviços</h2>
            <p>Descrição e atividade dos serviços prestados. A atividade preenche os códigos e a alíquota.</p>
          </header>
          <div className="fgrid g4">
            <Field label="Descrição do serviço" req span={4} error={e("descricao")}>
              <Textarea rows={3} style={{ width: "100%" }} value={descricao} maxLength={2000} onChange={(ev) => setDescricao(ev.target.value)} aria-label="Descrição do serviço" data-testid="nfse-descricao" />
            </Field>
            <Field label="Atividade de serviço" span={2} hint={(atividades.data ?? []).length === 0 && !atividades.isError ? "Cadastre atividades na aba Atividades de serviço" : undefined} error={e("atividade_id")}>
              <Select
                value={atividadeId}
                onChange={(ev) => escolherAtividade(ev.target.value)}
                placeholder="Sem atividade"
                options={(atividades.data ?? []).filter((a) => a.ativa || a.id === atividadeId).map((a) => ({ value: a.id, label: a.nome }))}
                aria-label="Atividade de serviço"
                data-testid="nfse-atividade"
              />
              <ErroAtividades />
            </Field>
            <Field label="Código de tributação nacional" req hint="6 números" error={e("codigo_tributacao")}>
              <Input className="num" value={codTrib} onChange={(ev) => setCodTrib(digits(ev.target.value, 6))} aria-label="Código de tributação nacional" data-testid="nfse-codigo" />
            </Field>
            <Field label="Código de tributação municipal" hint="3 números, se o município exigir" error={e("codigo_municipal")}>
              <Input className="num" value={codMun} onChange={(ev) => setCodMun(digits(ev.target.value, 3))} aria-label="Código de tributação municipal" />
            </Field>
            <Field label="Código NBS" hint="9 números" error={e("nbs")}>
              <Input className="num" value={nbs} onChange={(ev) => setNbs(digits(ev.target.value, 9))} aria-label="Código NBS" />
            </Field>
            <Field label="CNAE" hint="7 números" error={e("cnae")}>
              <Input className="num" value={cnae} onChange={(ev) => setCnae(digits(ev.target.value, 7))} aria-label="CNAE" />
            </Field>
            <EscolhaIBSCBS
              nbs={digits(nbs)}
              data={competencia || emissao.slice(0, 10)}
              indOp={ibsInd}
              classTrib={ibsClass}
              onChange={(i, c) => (setIbsInd(i), setIbsClass(c))}
              ativo={enviaIBSCBS(config.data)}
              erro={e("ibscbs_class_trib") ?? e("ibscbs_ind_op")}
            />
            <Field label="Descrição da atividade" span={2}>
              <Input value={descAtiv} onChange={(ev) => setDescAtiv(ev.target.value)} aria-label="Descrição da atividade" />
            </Field>
          </div>
        </section>

        {obraAceita && <ObraCampos obra={obra} onChange={setObra} erro={e} />}

        <section className="fsec reveal">
          <header>
            <h2>Valores da NFS-e</h2>
            <p>Valor dos serviços, deduções, alíquota e ISS.</p>
          </header>
          <div className="fgrid g4">
            <Field label="Valor dos serviços" req error={e("valor_servicos")}>
              <Input className="num" value={valor} onChange={(ev) => setValor(ev.target.value)} placeholder="0,00" aria-label="Valor dos serviços" data-testid="nfse-valor" />
            </Field>
            <Field label="Valor das deduções" error={e("deducoes")}>
              <Input className="num" value={deducoes} onChange={(ev) => setDeducoes(ev.target.value)} placeholder="0,00" aria-label="Valor das deduções" />
            </Field>
            <Field label="Descontos" hint="Desconto incondicionado" error={e("descontos")}>
              <Input className="num" value={descontos} onChange={(ev) => setDescontos(ev.target.value)} placeholder="0,00" aria-label="Descontos" />
            </Field>
            <Field label="Base de cálculo do ISS" hint="Serviços menos deduções e descontos">
              <Input className="num" value={tot ? brl(tot.base) : ""} readOnly aria-label="Base de cálculo do ISS" />
            </Field>
            <Field label="% Alíquota do ISS" error={e("aliquota_iss")}>
              <Input className="num" value={aliquota} onChange={(ev) => setAliquota(ev.target.value)} placeholder="0,00" aria-label="Alíquota do ISS" data-testid="nfse-aliquota" />
            </Field>
            <Field label="Valor do ISS">
              <Input className="num" value={tot ? brl(tot.iss) : ""} readOnly aria-label="Valor do ISS" />
            </Field>
            <div style={{ alignSelf: "end", paddingBottom: 6 }}>
              <label style={{ display: "flex", gap: 8, alignItems: "center", fontSize: 13 }}>
                <input type="checkbox" checked={retido} onChange={(ev) => setRetido(ev.target.checked)} data-testid="nfse-retido" />
                ISS retido pelo tomador
              </label>
            </div>
          </div>
        </section>

        <section className="fsec reveal">
          <header>
            <h2>Outros impostos</h2>
            <p>
              {semPisCofins
                ? "IR, CSLL e INSS. Informe a alíquota (o valor é calculado) ou apenas o valor. PIS e Cofins foram extintos em 2027 e não são incluídos na nota."
                : "IR, CSLL, COFINS, PIS e INSS. Informe a alíquota (o valor é calculado) ou apenas o valor."}
            </p>
          </header>
          {IMPOSTOS.filter((k) => !semPisCofins || (k !== "cofins" && k !== "pis")).map((k) => (
            <div className="nfse-imp" key={k}>
              <b>{ROTULO[k]}</b>
              <Field label={`Alíquota ${ROTULO[k]} %`} error={e(`impostos.${k}.aliquota`)}>
                <Input className="num" value={imp[k].aliquota} onChange={(ev) => setImp({ ...imp, [k]: { ...imp[k], aliquota: ev.target.value } })} placeholder="0,00" aria-label={`Alíquota ${ROTULO[k]}`} />
              </Field>
              <Field label={`Valor ${ROTULO[k]}`} error={e(`impostos.${k}.valor`)}>
                <Input className="num" value={imp[k].valor} onChange={(ev) => setImp({ ...imp, [k]: { ...imp[k], valor: ev.target.value } })} placeholder={tot ? virgula(tot[k]) : "0,00"} aria-label={`Valor ${ROTULO[k]}`} />
              </Field>
            </div>
          ))}
        </section>

        <section className="fsec reveal">
          <header>
            <h2>Confira os totais da nota</h2>
            <p>Calculados pelos valores e impostos da NFS-e.</p>
          </header>
          <div className="fis-total">
            <div>
              <small>Total líquido · valor que o tomador paga</small>
              <b data-testid="nfse-liquido">{brl(tot?.liquido ?? "0")}</b>
            </div>
            <label className="sw-label">
              <Switch checked={descontar} onChange={(v) => (setTocou(true), setDescontar(v))} label={rotuloDescontar} />
              {rotuloDescontar}
            </label>
          </div>
          <div className="nfse-totais">
            {(
              [
                ["Valor dos serviços", tot?.servicos],
                ["Deduções", tot?.deducoes],
                ["Descontos", tot?.descontos],
                ["Base de cálculo do ISS", tot?.base],
                ["ISS", tot?.iss],
                ["Total retido", tot?.retido],
              ] as const
            ).map(([r, v]) => (
              <div key={r}>
                <small>{r}</small>
                <b>{brl(v ?? "0")}</b>
              </div>
            ))}
          </div>
          {informativos.length > 0 && (
            <div className="note warn fis-aviso reveal" style={{ marginTop: 14 }} data-testid="informativos-nfse">
              <ul>
                {informativos.map((a) => (
                  <li key={a}>{a}</li>
                ))}
              </ul>
            </div>
          )}
          <div style={{ marginTop: 14 }}>
            <Field label="Informações complementares" hint="Incluídas na NFS-e, junto com as da configuração da loja.">
              <textarea rows={3} style={{ width: "100%" }} value={info} maxLength={2000} onChange={(ev) => setInfo(ev.target.value)} aria-label="Informações complementares" />
            </Field>
          </div>
        </section>
      </div>
      <div className="savebar" style={{ marginLeft: 0, maxWidth: 1100 }}>
        <span className="muted" data-testid="avisos-form">
          {avisos.length > 0 ? `Para emitir falta: ${avisos.join("; ")}.` : "Salva como rascunho: nada é enviado à Sefin até a emissão."}
        </span>
        <div className="actions">
          <Link to="/fiscal/nfse" className="btn ghost">
            Cancelar
          </Link>
          {can("fiscal.nfse.emitir") && (
            <button className="btn" onClick={() => salvar(true)} disabled={salvando || !natureza || avisos.length > 0} data-testid="salvar-emitir-nfse">
              {id ? "Atualizar e emitir" : "Cadastrar e emitir"}
            </button>
          )}
          <button className="btn primary" onClick={() => salvar(false)} disabled={salvando || !natureza} data-testid="salvar-nfse">
            {salvando ? "Salvando…" : id ? "Atualizar" : "Cadastrar"}
          </button>
        </div>
      </div>
    </section>
  );
}
