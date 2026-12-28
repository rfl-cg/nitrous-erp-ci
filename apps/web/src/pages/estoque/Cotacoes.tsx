import { CelulaProduto } from "../../ui/LinhaProduto";
import { msgErroSimples, msgCampos, temErrosDeCampo } from "../../lib/erro";
import { acaoConflitoDeEdicao } from "../../lib/versao-edicao";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { ArrowLeft, ArrowsClockwise, ClipboardText, Copy, EnvelopeSimple, PencilSimple, Plus, ShoppingCart, Sparkle, Trash } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import { brl, compraSituacaoClass, compraSituacaoLabel, dataHoraBR, plural, contagem, digits } from "../../lib/format";
import { api, useCan, useMe } from "../../lib/session";
import { lerSuporte } from "../../lib/suporte";
import { Field, Spinner, useConfirm, useToast, ThAcoes, Input, Popover } from "../../ui/ui";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { useAvisarFalha } from "../../ui/useAvisarFalha";
import { ChipFiltro } from "../../ui/ChipFiltro";
import { ChipTexto } from "../../ui/ChipTexto";
import { ItemFiltro } from "../../ui/ItemFiltro";
import { ItensExportar } from "../../ui/ItensExportar";
import { useExportacao } from "../../ui/useExportacao";
import { urlExportacao, type FormatoExportacao } from "../../lib/urlExportacao";
import { gatilhoMais } from "../../ui/GatilhoMais";
import { Anexos } from "../../ui/Anexos";
import { EmailInput } from "../../ui/EmailInput";
import { FornecedorFiltro } from "../../ui/FornecedorFiltro";
import { buscarFornecedores, useLojas, useCustoOculto } from "../../lib/listas-apoio";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroCarregar, erroDoDetalhe, estadoDaLista } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { LinkLinha } from "../../ui/LinkLinha";
import { useCopiar } from "../../ui/useCopiar";
import { LinkPublico } from "../../ui/LinkPublico";
import { CarregarMais, ContagemLista, TabelaResponsiva, type ColunaResponsiva } from "../../ui/ListaCartoes";
import { useListaPaginada } from "../../lib/useListaPaginada";
import { BuscaSelect } from "../itens/comum";
import { BuscaItem, CamposExtrasInputs, dataBRd, ComprasTabs, hoje, periodoDoMes, PeriodoPicker, VazioPeriodo, type Periodo } from "./comum";
import { apiNum, inteiro, parseNum, qtd, quantidadeEditavel } from "../../lib/numeros";
import { useIrParaErro } from "../../lib/ir-para-erro";
import { useSaidaSegura } from "../../lib/saida-segura";
import { lerTodasAsPaginas } from "../../lib/csv";
import { useCodigoGerente } from "../../ui/CodigoGerenteModal";

/** Teto da leitura dos produtos de um fornecedor na cotação (ROB-30); acima dele o aviso diz que parou. */
const MAX_PRODUTOS_FORNECEDOR = 50_000;

const SIT: Record<string, { l: string; c: string }> = {
  rascunho: { l: "Rascunho", c: "s-draft" },
  aguardando: { l: "Aguardando respostas", c: "s-wait" },
  respondida: { l: "Respondida", c: "s-info" },
  compra_gerada: { l: "Compra gerada", c: "s-ok" },
};

const COLUNAS_COTACOES: ColunaResponsiva[] = [
  { id: "0", label: "", prioridade: 1, papel: "selecao" },
  { id: "1", label: "Nº", prioridade: 1 },
  { id: "2", label: "Data", prioridade: 2 },
  { id: "3", label: "Prazo de entrega", prioridade: 2 },
  { id: "4", label: "Fornecedores", prioridade: 1 },
  { id: "5", label: "Respostas", prioridade: 2 },
  { id: "6", label: "Situação", prioridade: 1 },
];

export function CotacoesLista() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  // o item «N prazos de cotação» da Agenda abre a lista já filtrada pelo dia e pela loja dele, em todo o período
  const busca = useSearch({ strict: false }) as { prazo?: string; loja_id?: string; sem_compra?: boolean };
  const lojaDoLink = useMe().data?.lojas.find((l) => l.id === busca.loja_id)?.nome;
  const [escolhido, setPeriodo] = useState<Periodo | null>(null);
  const [numero, setNumero] = useState("");
  const [prazoEscolhido, setPrazo] = useState("");
  const [produto, setProduto] = useState<{ id: string; nome: string } | null>(null);
  const [loja, setLoja] = useState("");
  const lojas = useLojas();
  const exportacao = useExportacao();
  const prazo = prazoEscolhido || busca.prazo;
  // por número ou por prazo, o que se procura pode ser de qualquer época: sem período escolhido, vale todo o período
  const periodo = escolhido ?? (prazo || numero ? { de: "", ate: "", rotulo: "Todo o período" } : periodoDoMes());
  const [resp, setResp] = useState("");
  const [forn, setForn] = useState<{ id: string; nome: string } | null>(null);
  const [sel, setSel] = useState<string[]>([]);
  const nav = useNavigate();
  // o que a lista e o «Exportar» filtram
  const filtros = { de: periodo.de || undefined, ate: periodo.ate || undefined, respondido: (resp || undefined) as "sim" | undefined, fornecedor_id: forn?.id, numero: numero || undefined, prazo, item_id: produto?.id, loja_id: loja || busca.loja_id, sem_compra: busca.sem_compra || undefined };
  const exportar = (formato: FormatoExportacao) => exportacao.baixar(urlExportacao("cotacoes", formato, null, filtros), { sucesso: "Arquivo exportado", falha: "Não foi possível exportar." });
  const q = useListaPaginada(["cotacoes", periodo.de, periodo.ate, resp, forn?.id, numero, prazo, produto?.id, loja, busca.loja_id, busca.sem_compra], (page, per_page) => api.call(api.client.GET("/cotacoes", { params: { query: { ...filtros, page, per_page } } })));
  const itens = q.data?.items ?? [];
  const nunca = !q.isLoading && !q.data?.ultimo_em && !resp && !forn && !prazo && !numero && !produto && !loja;
  const avisarFalha = useAvisarFalha(); // ROB-86: a API recusar a exclusão avisa; a seleção e a lista ficam como estavam
  const excluir = avisarFalha(async () => {
    if (!(await confirm(`Excluir ${contagem(sel.length, "cotação", "cotações")}?`, "Os links enviados aos fornecedores serão desativados.", "Excluir", true))) return;
    await api.call(api.client.POST("/cotacoes/excluir", { body: { ids: sel } }));
    setSel([]);
    toast("Cotações excluídas");
    qc.invalidateQueries({ queryKey: ["cotacoes"] });
  }, "Não foi possível excluir as cotações.");
  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Compras</div>
          <h1>Cotações</h1>
          <ContagemLista lista={q} />
        </div>
        <div className="actions">
          {sel.length > 0 && can("estoque.cotacoes.excluir") && (
            <button className="btn" onClick={excluir}>
              <Trash className="ic" />
              Excluir {sel.length}
            </button>
          )}
          {can("estoque.cotacoes.exportar") && (
            <Popover align="right" trigger={gatilhoMais({ rotulo: "Mais" })}>
              {(close) => <ItensExportar close={close} exportar={exportar} baixando={exportacao.baixando} />}
            </Popover>
          )}
          <PeriodoPicker valor={periodo} onChange={setPeriodo} proximo />
          {can("estoque.cotacoes.criar") && (
            <Link to="/estoque/cotacoes/nova" className="btn primary" data-testid="nova-cotacao">
              <Plus className="ic" />
              Nova cotação
            </Link>
          )}
        </div>
      </div>
      <ComprasTabs />
      <ErroApoio consultas={[[lojas, OQUE.lojas]]} />
      {!nunca && (
        <div className="toolbar reveal">
          {busca.prazo && <ChipFiltro rotulo="Prazo" valor={busca.prazo} opcoes={[{ value: busca.prazo, label: [dataBRd(busca.prazo), lojaDoLink, busca.sem_compra ? "sem compra gerada" : null].filter(Boolean).join(" · ") }]} aoEscolher={(v) => !v && nav({ to: "/estoque/cotacoes" })} />}
          <ChipFiltro rotulo="Respondido" valor={resp} opcoes={[{ value: "", label: "Todas" }, { value: "sim", label: "Todos responderam" }, { value: "nao", label: "Resposta pendente" }]} aoEscolher={setResp} texto={resp === "sim" ? "Todos" : "Resposta pendente"} semLimpar />
          <FornecedorFiltro valor={forn?.id} nome={forn?.nome} placeholder="Nome ou CNPJ" detalhe="nenhum" aoEscolher={(p) => setForn({ id: p.id, nome: p.nome })} aoLimpar={() => setForn(null)} />
          <ItemFiltro valor={produto?.id} nome={produto?.nome} aoEscolher={(i) => (setProduto(i), setSel([]))} aoLimpar={() => setProduto(null)} />
          <ChipTexto rotulo="Número" valor={numero} aoAplicar={(v) => (setNumero(digits(v)), setSel([]))} dica="Número da cotação" />
          {!busca.prazo && <ChipTexto rotulo="Prazo de entrega" tipo="date" valor={prazoEscolhido} aoAplicar={(v) => (setPrazo(v), setSel([]))} />}
          {(lojas.data ?? []).length > 1 && <ChipFiltro rotulo="Loja" valor={loja} opcoes={(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))} aoEscolher={(v) => (setLoja(v), setSel([]))} alturaMax={320} comTitulo ausente="…" />}
        </div>
      )}
      <AvisoAtualizar q={q} />
      <CorpoDaLista
        q={q}
        oque="as cotações"
        vazio={nunca ? (
          <div className="empty-card reveal">
            <div className="ico">
              <ClipboardText className="ic" />
            </div>
            <h3>Nenhuma cotação cadastrada</h3>
            <p>Solicite preços a vários fornecedores de uma só vez: cada um recebe um link por e-mail e informa os valores, para comparação antes da compra.</p>
            <div className="btns">
              {can("estoque.cotacoes.criar") && (
                <Link to="/estoque/cotacoes/nova" className="btn primary">
                  <Plus className="ic" />
                  Nova cotação
                </Link>
              )}
            </div>
            <div className="benef">
              <div>
                <b>Um link por fornecedor</b>
                <small>O fornecedor responde pela página da cotação, sem telefonema nem planilha.</small>
              </div>
              <div>
                <b>Compare as respostas</b>
                <small>Valor de cada item, frete e total de cada fornecedor lado a lado.</small>
              </div>
              <div>
                <b>Geração da compra em um clique</b>
                <small>A resposta selecionada gera a compra com os valores preenchidos.</small>
              </div>
            </div>
          </div>
        ) : itens.length === 0 ? <VazioPeriodo periodo={periodo} ultimoEm={q.data?.ultimo_em} oque="cotação" artigo="a" onVer={setPeriodo} icon={<ClipboardText className="ic" />} /> : null}
      >
        <TabelaResponsiva rotulo="Cotações" paginada total={q.data?.total} className="table-wrap reveal" colunas={COLUNAS_COTACOES} reiniciar={JSON.stringify([periodo, itens.map(i => i.id)])} lote={{ quantidade: sel.length, limpar: () => setSel([]), acoes: can("estoque.cotacoes.excluir") ? <button className="btn" onClick={() => excluir()}>Excluir selecionadas</button> : null }}><table>
            <thead>
              <tr>
                <ThAcoes style={{ width: 36 }} rotulo="Selecionar" />
                <th>Nº</th>
                <th>Data</th>
                <th>Prazo de entrega</th>
                <th>Fornecedores</th>
                <th>Respostas</th>
                <th>Situação</th>
              </tr>
            </thead>
            <tbody>
              {itens.map((c, k) => (
                <tr key={c.id} style={{ ["--i" as string]: k }} {...linhaClicavel(() => nav({ to: "/estoque/cotacoes/$id", params: { id: c.id } }), { href: `/estoque/cotacoes/${c.id}` })} data-testid="linha-cotacao">
                  <td>
                    <input type="checkbox" aria-label={`Selecionar cotação ${c.numero}`} checked={sel.includes(c.id)} onChange={(e) => setSel(e.target.checked ? [...sel, c.id] : sel.filter((x) => x !== c.id))} />
                  </td>
                  <td className="mono"><LinkLinha href={`/estoque/cotacoes/${c.id}`}>{c.numero}</LinkLinha></td>
                  <td>{dataBRd(c.data)}</td>
                  <td>{dataBRd(c.prazo)}</td>
                  <td className="ell">{c.fornecedores}</td>
                  <td>
                    {c.respostas} de {c.total_fornecedores}
                  </td>
                  <td>
                    <span className={`status ${SIT[c.situacao].c}`}>{SIT[c.situacao].l}</span>
                  </td>
                </tr>
              ))}
            </tbody>
          </table></TabelaResponsiva>
      </CorpoDaLista>
      {/* ContagemLista já diz «200 de N» no título; o aviso do CarregarMais repetiria */}
      {estadoDaLista(q, itens.length === 0) === "ok" && <CarregarMais lista={q} avisarCorte={false} />}
      {node}
      {exportacao.node}
    </>
  );
}

type FornF = { fornecedor_id: string; nome: string; email: string; celular: string };
type ItemF = { item_id: string; foto_id?: string | null; nome: string; codigo: string; detalhes: string; quantidade: string; unidade: string };

/** Anexos internos da cotação (o fornecedor não vê); acompanham cada compra gerada. */
function AnexosCotacao({ id }: { id?: string }) {
  const can = useCan();
  return (
    <section className="fsec reveal" data-testid="cotacao-anexos">
      <header>
        <h2>Anexos</h2>
        <p>Uso interno: o fornecedor não vê, e eles acompanham a compra gerada. Até 10 arquivos.</p>
      </header>
      {id ? <Anexos entidade="cotacao" id={id} podeEditar={can("estoque.cotacoes.editar")} /> : <p className="muted small">Salve o rascunho para anexar arquivos.</p>}
    </section>
  );
}

export function CotacaoForm({ id }: { id?: string }) {
  const nav = useNavigate();
  const custoOculto = useCustoOculto();
  const qc = useQueryClient();
  const toast = useToast();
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
  const saida = useSaidaSegura(tocou);
  useEffect(() => {
    if (!id && config.data?.texto_cotacoes && !obsF) setObsF(config.data.texto_cotacoes);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- texto padrão só quando a configuração chega; não sobrescreve o que a pessoa digitou
  }, [config.data]);
  useEffect(() => {
    const d = existente.data;
    if (!d || versao) return;
    setData(d.data);
    setPrazo(d.prazo);
    setForns(d.fornecedores.map((f) => ({ fornecedor_id: f.fornecedor_id, nome: f.fornecedor_nome, email: f.email, celular: f.celular })));
    setItens(d.itens.map((i) => ({ item_id: i.item_id, foto_id: i.foto_id, nome: i.nome, codigo: "", detalhes: i.detalhes, quantidade: quantidadeEditavel(i.quantidade), unidade: i.unidade })));
    setObsF(d.obs_fornecedor);
    setObsI(d.obs_internas);
    setExtras(d.campos_extras);
    setVersao(d.atualizado_em);
  }, [existente.data, versao]);

  const addForn = async (p: Schemas["PessoaResumo"]) => {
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
      const produtos = await lerTodasAsPaginas((page, per_page) => api.call(api.client.GET("/produtos", { params: { query: { fornecedor_id: f.fornecedor_id, ativo: "true", page, per_page } } })), { porPagina: 200, maximo: MAX_PRODUTOS_FORNECEDOR, avisar: () => { cortado = true; } });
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
      saida.liberar();
      nav({ to: "/estoque/cotacoes/$id", params: { id: c.id } });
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
  if (id && erroDoDetalhe(existente)) return <ErroCarregar q={existente} oque="a cotação" />;
  if (id && !versao) return <Spinner />;
  return (
    <section className="view-form" onInput={() => setTocou(true)}>
      {saida.node}
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to="/estoque/cotacoes" className="back">
              <ArrowLeft className="ic sm" /> Cotações
            </Link>
          </div>
          <h1>{id ? `Editar cotação nº ${existente.data?.numero}` : "Nova cotação"}</h1>
        </div>
      </div>
      <div className="form-body" style={{ marginTop: 20, maxWidth: 1100 }}>
        <section className="fsec reveal">
          <header>
            <h2>Dados</h2>
            <p>Quando a cotação foi feita e até quando os produtos precisam chegar.</p>
          </header>
          <div className="fgrid g4">
            <Field label="Data" req error={erros.data}>
              <Input type="date" value={data} onChange={(e) => setData(e.target.value)} aria-label="Data" />
            </Field>
            <Field label="Prazo de recebimento" hint="O fornecedor vê este prazo" error={erros.prazo}>
              <Input type="date" value={prazo} onChange={(e) => setPrazo(e.target.value)} aria-label="Prazo de recebimento" />
            </Field>
          </div>
          <CamposExtrasInputs entidade="cotacao" valores={extras} onChange={setExtras} erros={erros} />
        </section>
        <section className="fsec reveal">
          <header>
            <h2>Fornecedores</h2>
            <p>Cada um recebe no e-mail informado o link para responder os valores.</p>
          </header>
          {forns.map((f, i) => (
            <div className="forn-row" key={f.fornecedor_id}>
              <span className="nm">{f.nome}</span>
              <EmailInput value={f.email} onChange={(e) => setForns(forns.map((x, j) => (j === i ? { ...x, email: e.target.value } : x)))} placeholder="E-mail *" aria-label={`E-mail de ${f.nome}`} className={erros[`fornecedores.${i}.email`] ? "invalid" : ""} />
              <input value={f.celular} onChange={(e) => setForns(forns.map((x, j) => (j === i ? { ...x, celular: e.target.value } : x)))} placeholder="Celular" aria-label={`Celular de ${f.nome}`} />
              <button className="btn" type="button" disabled={carregandoDe !== null} aria-busy={carregandoDe === f.fornecedor_id} onClick={() => void carregarItens(f)}>
                <ArrowsClockwise className="ic" />
                Carregar itens
              </button>
              <button className="icon-btn rm" onClick={() => (setTocou(true), setForns(forns.filter((_, j) => j !== i)))} aria-label={`Remover ${f.nome}`}>
                <Trash className="ic" />
              </button>
            </div>
          ))}
          <div className="addrow">
            <BuscaSelect
              label="Adicionar fornecedor"
              placeholder="Adicionar fornecedor"
              buscar={buscarFornecedores}
              render={(p) => (
                <>
                  {p.nome}
                  <small>{p.email || "sem e-mail"}</small>
                </>
              )}
              onPick={addForn}
            />
          </div>
          {erros.fornecedores && <small className="err">{erros.fornecedores}</small>}
        </section>
        <section className="fsec reveal">
          <header>
            <h2>Itens a cotar</h2>
            <p>Produtos e serviços, com detalhes ou variação e a quantidade a comprar.</p>
          </header>
          {itens.length > 0 && (
            <div className="table-wrap">
              <table aria-label="Itens a cotar" className="itab linhas-cartoes">
                <thead>
                  <tr>
                    <th>Item</th>
                    <th>Detalhes</th>
                    <th className="r">Quantidade</th>
                    <th>Unidade</th>
                    <ThAcoes rotulo="Remover" />
                  </tr>
                </thead>
                <tbody>
                  {itens.map((it, i) => (
                    <tr key={it.item_id}>
                      <td className="nome" data-label="Item">
                        <CelulaProduto foto={it.foto_id}><b>{it.nome}</b></CelulaProduto>
                      </td>
                      <td data-label="Detalhes">
                        <input className="cell txt" value={it.detalhes} onChange={(e) => setItens(itens.map((x, j) => (j === i ? { ...x, detalhes: e.target.value } : x)))} placeholder="Opcional" aria-label={`Detalhes de ${it.nome}`} />
                      </td>
                      <td className="r" data-label="Quantidade">
                        <input className={`cell num ${erros[`itens.${i}.quantidade`] ? "invalid" : ""}`} inputMode="decimal" value={it.quantidade} onChange={(e) => setItens(itens.map((x, j) => (j === i ? { ...x, quantidade: e.target.value } : x)))} aria-label={`Quantidade de ${it.nome}`} />
                      </td>
                      <td data-label="Unidade">
                        <input className="cell" style={{ width: 60, textAlign: "left" }} value={it.unidade} onChange={(e) => setItens(itens.map((x, j) => (j === i ? { ...x, unidade: e.target.value } : x)))} aria-label={`Unidade de ${it.nome}`} />
                      </td>
                      <td>
                        <button className="icon-btn rm" onClick={() => (setTocou(true), setItens(itens.filter((_, j) => j !== i)))} aria-label={`Remover ${it.nome}`}>
                          <Trash className="ic" />
                        </button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          <div className="addrow">
            <BuscaItem placeholder="Buscar produto ou serviço" onPick={(s) => !itens.some((i) => i.item_id === s.id) && (setTocou(true), setItens([...itens, { item_id: s.id, foto_id: s.foto_id, nome: s.nome, codigo: s.codigo, detalhes: "", quantidade: "", unidade: s.unidade_sigla }]))} />
          </div>
          {erros.itens && <small className="err">{erros.itens}</small>}
        </section>
        <section className="fsec reveal">
          <header>
            <h2>Observações</h2>
            <p>Conteúdo enviado ao fornecedor e conteúdo restrito à sua equipe.</p>
          </header>
          <div className="fgrid" style={{ gridTemplateColumns: "1fr 1fr" }}>
            <Field label="Para o fornecedor" hint="Aparece na página em que o fornecedor responde">
              <textarea rows={3} value={obsF} onChange={(e) => setObsF(e.target.value)} />
            </Field>
            <Field label="Internas" hint="O fornecedor não vê">
              <textarea rows={3} value={obsI} onChange={(e) => setObsI(e.target.value)} />
            </Field>
          </div>
        </section>
        <AnexosCotacao id={id} />
      </div>
      <div className="savebar" style={{ marginLeft: 0, maxWidth: 1100 }}>
        <span className="muted">
          {forns.length} fornecedores · {itens.length} itens
        </span>
        <div className="actions">
          <Link to="/estoque/cotacoes" className="btn ghost">
            Cancelar
          </Link>
          <button className="btn" onClick={() => salvar(false)} disabled={salvando} data-testid="salvar-cotacao">
            Salvar rascunho
          </button>
          <button className="btn primary" onClick={() => salvar(true)} disabled={salvando} data-testid="enviar-cotacao">
            <EnvelopeSimple className="ic" />
            Salvar e enviar
          </button>
        </div>
      </div>
    </section>
  );
}

export function CotacaoVer({ id }: { id: string }) {
  const [copiarComAviso] = useCopiar();
  const can = useCan();
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const { comGerente, node: gerenteNode } = useCodigoGerente();
  const custoOculto = useCustoOculto(); // custo-58: preços e links do fornecedor não vêm
  const q = useQuery({ queryKey: ["cotacao", id], queryFn: () => api.call(api.client.GET("/cotacoes/{id}", { params: { path: { id } } })) });
  const enviar = async () => {
    try {
      const r = await api.call(api.client.POST("/cotacoes/{id}/enviar", { params: { path: { id } }, body: {} }));
      toast(r.sem_email ? (custoOculto ? "Envio de e-mail desativado: solicite a quem tem acesso aos custos o envio dos links." : "Envio de e-mail desativado: use “Copiar links”.") : `Enviada para ${contagem(r.enviados, "fornecedor", "fornecedores")}`);
      qc.invalidateQueries({ queryKey: ["cotacao", id] });
      qc.invalidateQueries({ queryKey: ["link-publico"] }); // enviar renova a validade dos links
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível enviar."), "erro");
    }
  };
  const { executar, ocupado } = useAcaoUnica(enviar); // ROB-85: o duplo clique não manda dois pedidos
  if (erroDoDetalhe(q)) return <ErroCarregar q={q} oque="a cotação" />;
  if (q.isLoading || !q.data) return <Spinner />;
  const c = q.data;
  const gerada = c.situacao === "compra_gerada";
  const totais = c.fornecedores.map((f) => parseNum(f.total) || Infinity);
  const menorTotal = custoOculto ? NaN : Math.min(...totais); // custo-58: sem valores não há menor preço
  const gerar = async (modo: "fornecedor" | "melhor_preco", fornecedor_id?: string) => {
    try {
      // COM-02: fornecedor em espera pede confirmação; bloqueado o servidor recusa (com o motivo)
      const envolvidos = c.fornecedores.filter((f) => (modo === "fornecedor" ? f.fornecedor_id === fornecedor_id : c.itens.some((it) => it.melhor_fornecedor_id === f.fornecedor_id)));
      const espera = envolvidos.filter((f) => f.compra_situacao.situacao === "em_espera");
      if (espera.length && !envolvidos.some((f) => f.compra_situacao.situacao === "bloqueado")) {
        const ok = await confirm("Fornecedor em espera", espera.map((f) => `${f.fornecedor_nome}: ${f.compra_situacao.motivo || "sem motivo informado"}`).join("\n"), "Gerar mesmo assim");
        if (!ok) return;
      }
      const r = await comGerente((codigo_gerente) => api.call(api.client.POST("/cotacoes/{id}/gerar-compras", { params: { path: { id } }, body: { modo, fornecedor_id, codigo_gerente, ...(espera.length ? { confirmar_fornecedor_em_espera: true } : {}) } })));
      if (!r) return;
      qc.invalidateQueries({ queryKey: ["cotacao", id] });
      qc.invalidateQueries({ queryKey: ["compras-produtos"] }); // chave-dinamica: [rota, …] em estoque/Compras.tsx (rota = RotaCompra)
      toast(r.compras.length === 1 ? `Compra nº ${r.compras[0].numero} criada em ${r.compras[0].situacao.nome}. Confira e confirme.` : `${r.compras.length} compras criadas em ${r.compras[0].situacao.nome}.`);
      r.avisos?.forEach((a) => toast(a, "erro")); // anexo da cotação que não pôde ser copiado
      const rota = r.compras[0].tipo === "servico" ? "compras-servicos" : "compras-produtos";
      if (r.compras.length === 1) nav({ to: `/estoque/${rota}/$id/editar`, params: { id: r.compras[0].id } });
      else nav({ to: `/estoque/${rota}` });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível gerar a compra."), "erro");
    }
  };
  const copiar = async () => {
    await copiarComAviso(c.fornecedores.filter((f) => f.link).map((f) => `${f.fornecedor_nome}: ${f.link}`).join("\n"), { ok: "Links copiados", falha: "Não foi possível copiar os links. Selecione o texto e copie com Ctrl+C." });
  };
  return (
    <>
      {node}
      {gerenteNode}
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to="/estoque/cotacoes" className="back">
              <ArrowLeft className="ic sm" /> Cotações
            </Link>
          </div>
          <h1>
            Cotação nº {c.numero}{" "}
            <span className={`status ${SIT[c.situacao].c}`} style={{ verticalAlign: 4, marginLeft: 6 }}>
              {SIT[c.situacao].l}
            </span>
          </h1>
          <div className="sub">
            Emitida em {dataBRd(c.data)}
            {c.prazo && ` · prazo de recebimento ${dataBRd(c.prazo)}`} · {c.loja_nome} · {c.respostas} de {c.fornecedores.length} responderam
          </div>
        </div>
        <div className="actions">
          {!custoOculto && (
            <button className="btn" onClick={copiar}>
              <Copy className="ic" />
              Copiar links
            </button>
          )}
          {!gerada && can("estoque.cotacoes.editar") && (
            <>
              <button className="btn" onClick={executar} disabled={ocupado} aria-busy={ocupado} data-testid="reenviar">
                <EnvelopeSimple className="ic" />
                {c.enviada_em ? "Reenviar" : "Enviar"}
              </button>
              <Link to="/estoque/cotacoes/$id/editar" params={{ id }} className="btn">
                <PencilSimple className="ic" />
                Editar
              </Link>
            </>
          )}
        </div>
      </div>
      <div className="note reveal" style={{ marginTop: 18 }}>
        <Sparkle className="ic" />
        <div>
          <b>Comparativo.</b> O menor preço de cada item fica destacado. Gere a compra com a resposta de um fornecedor ou com o melhor preço de cada item (uma compra por fornecedor). A compra é criada em uma situação que não lança estoque, para conferência.
        </div>
      </div>
      <div className="table-wrap reveal">
        <table aria-label="Comparativo" className="cmp" data-testid="comparativo">
          <thead>
            <tr>
              <th>Item</th>
              <th>Qtd</th>
              {c.fornecedores.map((f) => (
                <th data-label={f.fornecedor_nome} key={f.id}>
                  {f.fornecedor_nome}
                  {f.compra_situacao.situacao !== "liberado" && (
                    <small className={`status ${compraSituacaoClass[f.compra_situacao.situacao]}`} title={f.compra_situacao.motivo || undefined} data-testid={`cotacao-compra-${f.compra_situacao.situacao}`}>
                      {compraSituacaoLabel[f.compra_situacao.situacao]} para compras
                    </small>
                  )}
                  <small>
                    {f.respondido_em ? `respondeu ${dataHoraBR(f.respondido_em)}` : f.enviado_em ? "aguardando" : "não enviado"} ·{" "}
                    {f.link && (
                      <a href={f.link} target="_blank" rel="noreferrer" data-testid={`link-${f.fornecedor_nome}`} style={{ color: "var(--accent)" }}>
                        abrir link
                      </a>
                    )}
                  </small>
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {c.itens.map((it) => (
              <tr key={it.id}>
                <td>
                  {it.nome}
                  {it.detalhes && <small className="muted"> · {it.detalhes}</small>}
                </td>
                <td className="num">
                  {qtd(it.quantidade)} {it.unidade}
                </td>
                {c.fornecedores.map((f) => {
                  const v = f.valores?.[it.id]; // custo-58: com o custo oculto os valores vêm vazios
                  return (
                    <td data-label={f.fornecedor_nome} key={f.id} className={`num ${v && it.melhor_fornecedor_id === f.fornecedor_id ? "best" : ""}`}>
                      {v ? brl(v) : <span className="muted">—</span>}
                    </td>
                  );
                })}
              </tr>
            ))}
            <tr>
              <td className="muted">Frete</td>
              <td />
              {c.fornecedores.map((f) => (
                <td data-label={f.fornecedor_nome} key={f.id} className="num">
                  {f.respondido_em && !custoOculto ? brl(f.frete || 0) : <span className="muted">—</span>}
                </td>
              ))}
            </tr>
            <tr>
              <td className="muted">Prazo de entrega</td>
              <td />
              {c.fornecedores.map((f) => (
                <td data-label={f.fornecedor_nome} key={f.id}>{f.prazo_entrega ? dataBRd(f.prazo_entrega) : <span className="muted">—</span>}</td>
              ))}
            </tr>
          </tbody>
          <tfoot>
            <tr>
              <td>Total</td>
              <td />
              {c.fornecedores.map((f, k) => (
                <td data-label={f.fornecedor_nome} key={f.id} className={`num ${f.respondido_em && totais[k] === menorTotal ? "best" : ""}`}>
                  {f.respondido_em ? brl(f.total) : <span className="muted">—</span>}
                </td>
              ))}
            </tr>
            <tr>
              <td />
              <td />
              {c.fornecedores.map((f) => (
                <td data-label={f.fornecedor_nome} key={f.id}>
                  {f.compra_numero ? (
                    <span className="status s-ok">Compra nº {f.compra_numero}</span>
                  ) : f.respondido_em && !gerada && can("estoque.compras.criar") ? (
                    <button className="btn primary" onClick={() => gerar("fornecedor", f.fornecedor_id)} data-testid={`gerar-${f.fornecedor_nome}`}>
                      <ShoppingCart className="ic" />
                      Gerar compra
                    </button>
                  ) : null}
                </td>
              ))}
            </tr>
          </tfoot>
        </table>
      </div>
      {!lerSuporte() && (
        <section className="card reveal cot-links" aria-label="Links dos fornecedores">
          <h2>Links dos fornecedores</h2>
          {c.fornecedores.map((f) => (
            <div className="cot-link" key={f.id} data-testid={`validade-${f.fornecedor_nome}`}>
              <b>{f.fornecedor_nome}</b>
              <LinkPublico tipo="cotacao_fornecedor" id={id} fornecedorId={f.fornecedor_id} pode={can("estoque.cotacoes.editar")} aoMudar={() => void qc.invalidateQueries({ queryKey: ["cotacao", id] })} />
            </div>
          ))}
        </section>
      )}
      {!gerada && c.respostas > 1 && can("estoque.compras.criar") && (
        <div className="addrow">
          <button className="btn" onClick={() => gerar("melhor_preco")} data-testid="gerar-melhor">
            <Sparkle className="ic" />
            Gerar compras com o melhor preço de cada item
          </button>
        </div>
      )}
      {(c.obs_fornecedor || c.obs_internas) && (
        <div className="fgrid" style={{ gridTemplateColumns: "1fr 1fr", marginTop: 18 }}>
          {c.obs_fornecedor && (
            <div className="fsec">
              <header>
                <h2>Para o fornecedor</h2>
              </header>
              <p style={{ margin: 0, whiteSpace: "pre-wrap" }}>{c.obs_fornecedor}</p>
            </div>
          )}
          {c.obs_internas && (
            <div className="fsec">
              <header>
                <h2>Internas</h2>
              </header>
              <p style={{ margin: 0, whiteSpace: "pre-wrap" }}>{c.obs_internas}</p>
            </div>
          )}
        </div>
      )}
      <div style={{ marginTop: 18 }}>
        <AnexosCotacao id={id} />
      </div>
    </>
  );
}
