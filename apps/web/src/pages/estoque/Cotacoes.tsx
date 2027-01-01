import { CelulaProduto } from "../../ui/LinhaProduto";
import { ArrowLeft, ArrowsClockwise, ClipboardText, Copy, EnvelopeSimple, PencilSimple, Plus, ShoppingCart, Sparkle, Trash } from "@phosphor-icons/react";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { lazy, Suspense, useRef, useState } from "react";
import { brl, compraSituacaoClass, compraSituacaoLabel, dataHoraBR, digits } from "../../lib/format";
import { useSaidaSegura } from "../../lib/saida-segura";
import { api, useCan, useMe } from "../../lib/session";
import { lerSuporte } from "../../lib/suporte";
import { useModoUI } from "../../shell/modo-ui";
import { Field, Spinner, ThAcoes, Input, Popover } from "../../ui/ui";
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
import { buscarFornecedores, useLojas } from "../../lib/listas-apoio";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroCarregar, erroDoDetalhe, estadoDaLista } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { LinkLinha } from "../../ui/LinkLinha";
import { LinkPublico } from "../../ui/LinkPublico";
import { CarregarMais, ContagemLista, TabelaResponsiva, type ColunaResponsiva } from "../../ui/ListaCartoes";
import { useListaPaginada } from "../../lib/useListaPaginada";
import { BuscaSelect } from "../itens/comum";
import { BuscaItem, CamposExtrasInputs, dataBRd, ComprasTabs, periodoDoMes, PeriodoPicker, VazioPeriodo, type Periodo } from "./comum";
import { qtd } from "../../lib/numeros";
import { SIT, useCotacaoForm, useCotacaoVer, useCotacoesExcluir } from "./cotacoesRegras";

const CotacoesListaCelular = lazy(() => import("./celular/CotacoesListaCelular"));
const CotacaoFormCelular = lazy(() => import("./celular/CotacaoFormCelular"));
const CotacaoVerCelular = lazy(() => import("./celular/CotacaoVerCelular"));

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
  return useModoUI() === "celular" ? (
    <Suspense fallback={<Spinner />}>
      <CotacoesListaCelular />
    </Suspense>
  ) : (
    <CotacoesListaMesa />
  );
}

function CotacoesListaMesa() {
  const can = useCan();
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
  const { excluir, node } = useCotacoesExcluir(() => setSel([]));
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
            <button className="btn" onClick={() => void excluir(sel)}>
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
        <TabelaResponsiva rotulo="Cotações" paginada total={q.data?.total} className="table-wrap reveal" colunas={COLUNAS_COTACOES} reiniciar={JSON.stringify([periodo, itens.map((i) => i.id)])} lote={{ quantidade: sel.length, limpar: () => setSel([]), acoes: can("estoque.cotacoes.excluir") ? <button className="btn" onClick={() => void excluir(sel)}>Excluir selecionadas</button> : null }}><table>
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
  return useModoUI() === "celular" ? (
    <Suspense fallback={<Spinner />}>
      <CotacaoFormCelular key={id ?? "nova"} id={id} />
    </Suspense>
  ) : (
    <CotacaoFormMesa id={id} />
  );
}

function CotacaoFormMesa({ id }: { id?: string }) {
  const liberar = useRef<() => void>(() => {});
  const f = useCotacaoForm(id, () => liberar.current());
  const saida = useSaidaSegura(f.tocou);
  liberar.current = saida.liberar;
  if (id && erroDoDetalhe(f.existente)) return <ErroCarregar q={f.existente} oque="a cotação" />;
  if (id && !f.versao) return <Spinner />;
  return (
    <section className="view-form" onInput={() => f.setTocou(true)}>
      {saida.node}
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to="/estoque/cotacoes" className="back">
              <ArrowLeft className="ic sm" /> Cotações
            </Link>
          </div>
          <h1>{id ? `Editar cotação nº ${f.existente.data?.numero}` : "Nova cotação"}</h1>
        </div>
      </div>
      <div className="form-body" style={{ marginTop: 20, maxWidth: 1100 }}>
        <section className="fsec reveal">
          <header>
            <h2>Dados</h2>
            <p>Quando a cotação foi feita e até quando os produtos precisam chegar.</p>
          </header>
          <div className="fgrid g4">
            <Field label="Data" req error={f.erros.data}>
              <Input type="date" value={f.data} onChange={(e) => f.setData(e.target.value)} aria-label="Data" />
            </Field>
            <Field label="Prazo de recebimento" hint="O fornecedor vê este prazo" error={f.erros.prazo}>
              <Input type="date" value={f.prazo} onChange={(e) => f.setPrazo(e.target.value)} aria-label="Prazo de recebimento" />
            </Field>
          </div>
          <CamposExtrasInputs entidade="cotacao" valores={f.extras} onChange={f.setExtras} erros={f.erros} />
        </section>
        <section className="fsec reveal">
          <header>
            <h2>Fornecedores</h2>
            <p>Cada um recebe no e-mail informado o link para responder os valores.</p>
          </header>
          {f.forns.map((forn, i) => (
            <div className="forn-row" key={forn.fornecedor_id}>
              <span className="nm">{forn.nome}</span>
              <EmailInput value={forn.email} onChange={(e) => f.setForns(f.forns.map((x, j) => (j === i ? { ...x, email: e.target.value } : x)))} placeholder="E-mail *" aria-label={`E-mail de ${forn.nome}`} className={f.erros[`fornecedores.${i}.email`] ? "invalid" : ""} />
              <input value={forn.celular} onChange={(e) => f.setForns(f.forns.map((x, j) => (j === i ? { ...x, celular: e.target.value } : x)))} placeholder="Celular" aria-label={`Celular de ${forn.nome}`} />
              <button className="btn" type="button" disabled={f.carregandoDe !== null} aria-busy={f.carregandoDe === forn.fornecedor_id} onClick={() => void f.carregarItens(forn)}>
                <ArrowsClockwise className="ic" />
                Carregar itens
              </button>
              <button className="icon-btn rm" onClick={() => (f.setTocou(true), f.setForns(f.forns.filter((_, j) => j !== i)))} aria-label={`Remover ${forn.nome}`}>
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
              onPick={f.addForn}
            />
          </div>
          {f.erros.fornecedores && <small className="err">{f.erros.fornecedores}</small>}
        </section>
        <section className="fsec reveal">
          <header>
            <h2>Itens a cotar</h2>
            <p>Produtos e serviços, com detalhes ou variação e a quantidade a comprar.</p>
          </header>
          {f.itens.length > 0 && (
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
                  {f.itens.map((it, i) => (
                    <tr key={it.item_id}>
                      <td className="nome" data-label="Item">
                        <CelulaProduto foto={it.foto_id}><b>{it.nome}</b></CelulaProduto>
                      </td>
                      <td data-label="Detalhes">
                        <input className="cell txt" value={it.detalhes} onChange={(e) => f.setItens(f.itens.map((x, j) => (j === i ? { ...x, detalhes: e.target.value } : x)))} placeholder="Opcional" aria-label={`Detalhes de ${it.nome}`} />
                      </td>
                      <td className="r" data-label="Quantidade">
                        <input className={`cell num ${f.erros[`itens.${i}.quantidade`] ? "invalid" : ""}`} inputMode="decimal" value={it.quantidade} onChange={(e) => f.setItens(f.itens.map((x, j) => (j === i ? { ...x, quantidade: e.target.value } : x)))} aria-label={`Quantidade de ${it.nome}`} />
                      </td>
                      <td data-label="Unidade">
                        <input className="cell" style={{ width: 60, textAlign: "left" }} value={it.unidade} onChange={(e) => f.setItens(f.itens.map((x, j) => (j === i ? { ...x, unidade: e.target.value } : x)))} aria-label={`Unidade de ${it.nome}`} />
                      </td>
                      <td>
                        <button className="icon-btn rm" onClick={() => (f.setTocou(true), f.setItens(f.itens.filter((_, j) => j !== i)))} aria-label={`Remover ${it.nome}`}>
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
            <BuscaItem placeholder="Buscar produto ou serviço" onPick={(s) => !f.itens.some((i) => i.item_id === s.id) && (f.setTocou(true), f.setItens([...f.itens, { item_id: s.id, foto_id: s.foto_id, nome: s.nome, codigo: s.codigo, detalhes: "", quantidade: "", unidade: s.unidade_sigla }]))} />
          </div>
          {f.erros.itens && <small className="err">{f.erros.itens}</small>}
        </section>
        <section className="fsec reveal">
          <header>
            <h2>Observações</h2>
            <p>Conteúdo enviado ao fornecedor e conteúdo restrito à sua equipe.</p>
          </header>
          <div className="fgrid" style={{ gridTemplateColumns: "1fr 1fr" }}>
            <Field label="Para o fornecedor" hint="Aparece na página em que o fornecedor responde">
              <textarea rows={3} value={f.obsF} onChange={(e) => f.setObsF(e.target.value)} />
            </Field>
            <Field label="Internas" hint="O fornecedor não vê">
              <textarea rows={3} value={f.obsI} onChange={(e) => f.setObsI(e.target.value)} />
            </Field>
          </div>
        </section>
        <AnexosCotacao id={id} />
      </div>
      <div className="savebar" style={{ marginLeft: 0, maxWidth: 1100 }}>
        <span className="muted">
          {f.forns.length} fornecedores · {f.itens.length} itens
        </span>
        <div className="actions">
          <Link to="/estoque/cotacoes" className="btn ghost">
            Cancelar
          </Link>
          <button className="btn" onClick={() => void f.salvar(false)} disabled={f.salvando} data-testid="salvar-cotacao">
            Salvar rascunho
          </button>
          <button className="btn primary" onClick={() => void f.salvar(true)} disabled={f.salvando} data-testid="enviar-cotacao">
            <EnvelopeSimple className="ic" />
            Salvar e enviar
          </button>
        </div>
      </div>
    </section>
  );
}

export function CotacaoVer({ id }: { id: string }) {
  return useModoUI() === "celular" ? (
    <Suspense fallback={<Spinner />}>
      <CotacaoVerCelular key={id} id={id} />
    </Suspense>
  ) : (
    <CotacaoVerMesa id={id} />
  );
}

function CotacaoVerMesa({ id }: { id: string }) {
  const can = useCan();
  const v = useCotacaoVer(id);
  if (erroDoDetalhe(v.q)) return <ErroCarregar q={v.q} oque="a cotação" />;
  if (v.q.isLoading || !v.c) return <Spinner />;
  const c = v.c;
  const gerada = c.situacao === "compra_gerada";
  return (
    <>
      {v.node}
      {v.gerenteNode}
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
          {!v.custoOculto && (
            <button className="btn" onClick={() => void v.copiar()}>
              <Copy className="ic" />
              Copiar links
            </button>
          )}
          {!gerada && can("estoque.cotacoes.editar") && (
            <>
              <button className="btn" onClick={() => void v.enviar()} disabled={v.enviando} aria-busy={v.enviando} data-testid="reenviar">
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
                  const val = f.valores?.[it.id]; // custo-58: com o custo oculto os valores vêm vazios
                  return (
                    <td data-label={f.fornecedor_nome} key={f.id} className={`num ${val && it.melhor_fornecedor_id === f.fornecedor_id ? "best" : ""}`}>
                      {val ? brl(val) : <span className="muted">—</span>}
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
                  {f.respondido_em && !v.custoOculto ? brl(f.frete || 0) : <span className="muted">—</span>}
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
                <td data-label={f.fornecedor_nome} key={f.id} className={`num ${f.respondido_em && v.totais[k] === v.menorTotal ? "best" : ""}`}>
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
                    <button className="btn primary" onClick={() => void v.gerar("fornecedor", f.fornecedor_id)} data-testid={`gerar-${f.fornecedor_nome}`}>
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
              <LinkPublico tipo="cotacao_fornecedor" id={id} fornecedorId={f.fornecedor_id} pode={can("estoque.cotacoes.editar")} aoMudar={() => { void v.qc.invalidateQueries({ queryKey: ["cotacao", id] }); }} />
            </div>
          ))}
        </section>
      )}
      {!gerada && c.respostas > 1 && can("estoque.compras.criar") && (
        <div className="addrow">
          <button className="btn" onClick={() => void v.gerar("melhor_preco")} data-testid="gerar-melhor">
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
