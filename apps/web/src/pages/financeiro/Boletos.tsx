import { ehListaTexto, usePrefLocal } from "../../lib/prefs-local";
import { RodapePaginacao } from "../../ui/Paginacao";
import { msgErroSimples } from "../../lib/erro";
import { imprimirOuEscolher } from "../../lib/documentos";
import { useRegistrosPorPagina } from "../../lib/gerais";
import { TabelaResponsiva, type ColunaResponsiva } from "../../ui/ListaCartoes";
import { Barcode, ClockCounterClockwise, DotsThree, DownloadSimple, EnvelopeSimple, Eye, FileArrowDown, FileArrowUp, Flag, Funnel, MagnifyingGlass, Plus, Prohibit, Printer, X } from "@phosphor-icons/react";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { brl, iniciaisAttrs, plural } from "../../lib/format";
import { api, useCan, usePodeImprimir } from "../../lib/session";
import { Empty, Field, Input, Modal, Popover, Spinner, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { gatilhoMais } from "../../ui/GatilhoMais";
import { useBaixarArquivo } from "../../ui/useBaixarArquivo";
import { ColunasMenu } from "../../ui/ColunasMenu";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { CelulaAbrir } from "../../ui/LinkLinha";
import { EnviarBoletoModal } from "./BoletoEnvio";
import { CampoPlanoConta, CamposConta } from "./CamposConta";
import { AvisoHomologacao, BoletoDocumento, SeloBoleto, SITUACAO_BOLETO, type Boleto } from "./boletoComum";
import { contasDoPlano, dataBRd, EntidadeEscolhida, errosDe, FinTabs, periodoDoMes, OQUE, PeriodoPicker, useFinContas, useFinFormas, useFinPlano, VazioPeriodo, type Periodo } from "./comum";
import { fmtDataHoraSeg } from "../../lib/datas";
import { useCentros } from "../../lib/listas-apoio";
import { useDebouncedValor, usePaginaQueReinicia } from "../../lib/debounce";
import { parseNum } from "../../lib/numeros";
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";

// Colunas do "Gerenciar colunas" da referência: as marcadas aparecem de fábrica.
const COLUNAS: { chave: string; rotulo: string; padrao: boolean }[] = [
  { chave: "numero", rotulo: "N°", padrao: false },
  { chave: "boleto", rotulo: "Boleto", padrao: true },
  { chave: "descricao", rotulo: "Descrição", padrao: true },
  { chave: "entidade", rotulo: "Entidade", padrao: true },
  { chave: "plano", rotulo: "Plano de contas", padrao: false },
  { chave: "pagamento", rotulo: "Pagamento", padrao: true },
  { chave: "vencimento", rotulo: "Vencimento", padrao: true },
  { chave: "competencia", rotulo: "Data de competência", padrao: false },
  { chave: "compensacao", rotulo: "Data da compensação", padrao: false },
  { chave: "situacao", rotulo: "Situação", padrao: true },
  { chave: "valor", rotulo: "Valor", padrao: true },
  { chave: "loja", rotulo: "Loja", padrao: false },
];

const COLUNAS_PADRAO = COLUNAS.filter((c) => c.padrao).map((c) => c.chave);

type Busca = { numero: string; nosso: string; descricao: string; plano: string; centro: string; forma: string; conta: string; situacao: string; valorDe: string; valorAte: string; nfe: string; nfse: string; clienteId: string; clienteNome: string };
const BUSCA_VAZIA: Busca = { numero: "", nosso: "", descricao: "", plano: "", centro: "", forma: "", conta: "", situacao: "", valorDe: "", valorAte: "", nfe: "", nfse: "", clienteId: "", clienteNome: "" };

export function BoletosLista() {
  const registrosPorPagina = useRegistrosPorPagina();
  const can = useCan();
  const podeImp = usePodeImprimir()("financeiro.boletos");
  const podeEnviar = can("financeiro.boletos.editar") && can("financeiro.receber.ver"); // mesmas permissões do «Enviar boleto» da conta a receber
  const qc = useQueryClient();
  const toast = useToast();
  const { baixar, baixando } = useBaixarArquivo();
  const nav = useNavigate();
  const { confirm, node } = useConfirm();
  const [periodo, setPeriodo] = useState<Periodo>(periodoDoMes());
  const [q, setQ] = useState("");
  const busca = useDebouncedValor(q, 250);
  const [situacao, setSituacao] = useState("");
  const [avancada, setAvancada] = useState(false);
  const [form, setForm] = useState<Busca>(BUSCA_VAZIA);
  const [filtro, setFiltro] = useState<Busca>(BUSCA_VAZIA);
  const [page, setPage] = usePaginaQueReinicia(busca); // volta à 1 junto com a busca atrasada, sem consulta com a página velha
  const [colunas, setColunas] = usePrefLocal<string[]>("fin-boletos-colunas", COLUNAS_PADRAO, ehListaTexto);
  const [ver, setVer] = useState<string | null>(null);
  const [gerar, setGerar] = useState(false);
  const [envio, setEnvio] = useState<{ id: string; numero: number }[] | null>(null);
  const plano = useFinPlano();
  const centros = useCentros();
  const formas = useFinFormas();
  const contas = useFinContas();

  const alternarColuna = (chave: string) => {
    const novo = colunas.includes(chave) ? colunas.filter((c) => c !== chave) : [...colunas, chave];
    setColunas(novo);
  };
  const col = (chave: string) => colunas.includes(chave);

  // os filtros da tela; a lista e as sugestões da busca partem deles
  const filtros = () => ({
    situacao: (filtro.situacao || situacao || undefined) as never,
    de: periodo.de || undefined,
    ate: periodo.ate || undefined,
    numero: filtro.numero ? Number(filtro.numero) : undefined,
    nosso_numero: filtro.nosso || undefined,
    descricao: filtro.descricao || undefined,
    plano_conta_id: filtro.plano || undefined,
    centro_custo_id: filtro.centro || undefined,
    forma_pagamento_id: filtro.forma || undefined,
    conta_bancaria_id: filtro.conta || undefined,
    valor_de: filtro.valorDe ? String(parseNum(filtro.valorDe)) : undefined,
    valor_ate: filtro.valorAte ? String(parseNum(filtro.valorAte)) : undefined,
    nfe: filtro.nfe || undefined,
    nfse: filtro.nfse || undefined,
    pessoa_id: filtro.clienteId || undefined,
  });
  const consultar = (texto: string | undefined, page: number, per_page: number, signal?: AbortSignal) =>
    api.call(api.client.GET("/financeiro/boletos", { params: { query: { ...filtros(), q: texto, page, per_page } }, signal }));
  const lista = useQuery({
    queryKey: ["boletos", "lista", busca, situacao, filtro, periodo.de, periodo.ate, page, registrosPorPagina],
    queryFn: () => consultar(busca || undefined, page, registrosPorPagina),
    placeholderData: keepPreviousData,
  });
  const itens = lista.data?.items ?? [];
  const recarregar = () => {
    qc.invalidateQueries({ queryKey: ["boletos"] });
    qc.invalidateQueries({ queryKey: ["receber"] }); // chave-dinamica: [tipo, "lista", …] em financeiro/Lancamentos.tsx
  };
  const filtrando = JSON.stringify(filtro) !== JSON.stringify(BUSCA_VAZIA);
  const aplicar = () => (setFiltro(form), setPage(1), setAvancada(false));
  const limpar = () => (setForm(BUSCA_VAZIA), setFiltro(BUSCA_VAZIA), setSituacao(""), setPage(1));

  const cancelar = async (b: Boleto) => {
    const enviado = b.situacao === "enviado" || b.situacao === "protestado";
    if (!(await confirm(`Cancelar o boleto ${b.nosso_numero}?`, b.canal === "api" ? "O cancelamento é feito imediatamente no banco. Se o cliente já pagou, o banco recusa." : enviado ? "O boleto já foi enviado ao banco: o pedido de baixa segue na próxima remessa. Até a baixa pelo banco, um pagamento ainda pode constar no retorno." : "O boleto ainda não foi enviado ao banco e é cancelado imediatamente.", "Cancelar boleto", true))) return;
    try {
      await api.call(api.client.POST("/financeiro/boletos/{id}/cancelar", { params: { path: { id: b.id } } }));
      toast(enviado ? "Boleto cancelado. O pedido de baixa segue na próxima remessa." : "Boleto cancelado");
      recarregar();
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  };
  const consultarBanco = async (b: Boleto) => {
    try {
      const novo = await api.call(api.client.POST("/financeiro/boletos/{id}/consultar-banco", { params: { path: { id: b.id } } }));
      toast(novo.situacao === "pago" ? "Pagamento confirmado pelo banco e baixado" : "Situação atualizada com o banco");
      recarregar();
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  };
  // banco sem busca por referência (C6): a emissão sem resposta só é resolvida por uma pessoa que conferiu no banco
  const [conferindo, setConferindo] = useState<Boleto | null>(null);
  const [codigoConf, setCodigoConf] = useState("");
  const [erroConf, setErroConf] = useState("");
  const conferir = async (b: Boleto, registrado: boolean, codigo?: string) => {
    try {
      await api.call(api.client.POST("/financeiro/boletos/{id}/conferir-emissao", { params: { path: { id: b.id } }, body: { registrado, codigo } }));
      toast(registrado ? "Boleto vinculado ao código do banco" : "Lançamento liberado para gerar outro boleto");
      setConferindo(null);
      setCodigoConf("");
      recarregar();
    } catch (e) {
      if (registrado) setErroConf(errosDe(e).codigo ?? msgErroSimples(e));
      else toast(msgErroSimples(e), "erro");
    }
  };
  const naoRegistrado = async (b: Boleto) => {
    if (!(await confirm("Conferido: não foi registrado", "Confirme no portal do banco que NENHUM boleto deste lançamento existe. O lançamento fica livre para gerar outro; se o banco o tiver registrado, haverá dois boletos.", "Não foi registrado", true))) return;
    await conferir(b, false);
  };
  const pdfBanco = (b: Boleto) =>
    baixar(`/financeiro/boletos/${b.id}/pdf-banco`, { nomeArquivo: () => `boleto-${b.nosso_numero || b.id}.pdf`, falha: "Não foi possível concluir." });
  const protestar = async (b: Boleto) => {
    if (!(await confirm(`Pedir o protesto do boleto ${b.nosso_numero}?`, "A instrução de protesto segue na próxima remessa. O banco confirma no retorno.", "Pedir protesto", true))) return;
    try {
      await api.call(api.client.POST("/financeiro/boletos/{id}/protestar", { params: { path: { id: b.id } } }));
      toast("Protesto solicitado: segue na próxima remessa");
      recarregar();
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  };

  const resumo = lista.data?.resumo ?? [];
  const vazioTotal = !lista.isLoading && itens.length === 0 && !busca && !filtrando && !situacao;

  return (
    <>
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">Financeiro</div>
          <h1>Boletos emitidos</h1>
        </div>
        <div className="actions">
          <Popover
            align="right"
            trigger={gatilhoMais({ testid: "mais-acoes-boletos" })}
          >
            {(close) => (
              <>
                {can("financeiro.boletos.exportar") && (
                  <Link to="/financeiro/boletos/remessa" className="it" onClick={close}>
                    <FileArrowUp className="ic" />
                    Exportar remessa
                  </Link>
                )}
                {can("financeiro.boletos.importar") && (
                  <Link to="/financeiro/boletos/retorno" className="it" onClick={close}>
                    <FileArrowDown className="ic" />
                    Importar retorno
                  </Link>
                )}
              </>
            )}
          </Popover>
          <ColunasMenu
            colunas={COLUNAS.map((c) => ({ id: c.chave, rotulo: c.rotulo }))}
            visiveis={colunas}
            aoAlternar={(chave) => alternarColuna(chave)}
            rotulo="Gerenciar colunas"
            variante="icone"
            moldura={{ style: { padding: 8, display: "grid", gap: 6, minWidth: 210 } }}
            linha={{ className: "fin-bool", style: { gap: 8 } }}
          />
          <PeriodoPicker valor={periodo} onChange={(p) => (setPeriodo(p), setPage(1))} proximo />
          {can("financeiro.boletos.criar") && (
            <button className="btn" onClick={() => setGerar(true)} data-testid="gerar-boletos">
              <Barcode className="ic" />
              Gerar boletos
            </button>
          )}
          {can("financeiro.receber.criar") && (
            <Link to="/financeiro/contas-a-receber/novo" className="btn primary" data-testid="adicionar-boleto">
              <Plus className="ic" />
              Novo boleto
            </Link>
          )}
        </div>
      </div>
      <FinTabs />

      {resumo.length > 0 && (
        <div className="bol-resumo reveal" role="group" aria-label="Situação dos boletos">
          {resumo.map((r) => (
            <button key={r.situacao} aria-pressed={situacao === r.situacao} onClick={() => (setSituacao(situacao === r.situacao ? "" : r.situacao), setPage(1))} data-testid={`resumo-${r.situacao}`}>
              <span>{SITUACAO_BOLETO[r.situacao]?.rotulo ?? r.situacao}</span>
              <b>{brl(r.valor)}</b>
              <small className="muted">{r.quantidade} {plural(r.quantidade, "boleto", "boletos")}</small>
            </button>
          ))}
        </div>
      )}

      <div className="toolbar reveal">
        <CampoBusca
          valor={q} aoMudar={setQ} rotulo="Buscar boleto" data-testid="busca-boleto" placeholder="Descrição, cliente, nº do boleto"
          sugestoes={{
            buscar: async (t, signal) => (await consultar(t, 1, MAX_SUGESTOES, signal)).items ?? [],
            linha: (b) => ({ titulo: b.descricao, detalhe: [b.entidade_nome, b.nosso_numero, `vencimento ${dataBRd(b.vencimento)}`].filter(Boolean).join(" · "), colunas: [{ titulo: "Valor", valor: brl(b.valor) }] }),
            abrir: (b) => setVer(b.id),
          }}
        />
        <button className={`chip ${filtrando ? "on" : ""}`} onClick={() => setAvancada(!avancada)} aria-expanded={avancada}>
          <Funnel className="ic" />
          Busca avançada
        </button>
        {(filtrando || situacao) && (
          <button className="chip" onClick={limpar}>
            <X className="ic" />
            Limpar filtros
          </button>
        )}
      </div>

      {avancada && (
        <div className="fin-busca reveal">
          <ErroApoio consultas={[[plano, OQUE.plano], [centros, OQUE.centros], [formas, OQUE.formas], [contas, OQUE.contas]]} />
          <div className="fgrid g4">
            <Field label="Cód. interno">
              <Input inputMode="numeric" value={form.numero} onChange={(e) => setForm({ ...form, numero: e.target.value })} />
            </Field>
            <Field label="Nº boleto">
              <Input value={form.nosso} onChange={(e) => setForm({ ...form, nosso: e.target.value })} />
            </Field>
            <Field label="Descrição" span={2}>
              <Input value={form.descricao} onChange={(e) => setForm({ ...form, descricao: e.target.value })} />
            </Field>
            <CampoPlanoConta valor={form} onChange={setForm} contas={contasDoPlano(plano.data, "receber")} />
            <Field como="grupo" label="Cliente" span={2}>
              <EntidadeEscolhida
                tipo="cliente"
                escolhida={form.clienteId ? { nome: form.clienteNome } : null}
                onPick={(p) => setForm({ ...form, clienteId: p.id, clienteNome: p.nome })}
                onLimpar={() => setForm({ ...form, clienteId: "", clienteNome: "" })}
                rotulo="Limpar"
              />
            </Field>
            <CamposConta
              valor={form}
              onChange={setForm}
              situacoes={Object.entries(SITUACAO_BOLETO).map(([value, s]) => ({ value, label: s.rotulo }))}
              contas={contas.data?.items ?? []}
              centros={centros.data ?? []}
              formas={(formas.data ?? []).filter((f) => f.emite_boleto)}
              rotuloForma="Forma de recebimento"
              nfse
            />
          </div>
          <div className="acts">
            <button className="btn ghost" onClick={limpar}>
              Limpar
            </button>
            <button className="btn primary" onClick={aplicar}>
              Buscar
            </button>
          </div>
        </div>
      )}

      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque="os boletos"
        vazio={itens.length === 0 ? (
          vazioTotal ? (
            <div className="reveal" data-testid="boletos-vazio">
              <Empty
                icon={<Barcode className="ic" />}
                title="Nenhum boleto emitido"
                text="Os boletos são gerados a partir dos recebimentos com forma de pagamento boleto. Aqui é possível imprimir, enviar ao cliente e enviar e receber arquivos do banco."
                action={
                  <div style={{ display: "flex", flexWrap: "wrap", justifyContent: "center", gap: 8, marginTop: 8 }}>
                    {can("financeiro.receber.criar") && (
                      <Link to="/financeiro/contas-a-receber/novo" className="btn primary">
                        <Plus className="ic" />
                        Novo boleto
                      </Link>
                    )}
                    {can("financeiro.boletos.criar") && (
                      <button className="btn" onClick={() => setGerar(true)}>
                        Gerar a partir de recebimentos
                      </button>
                    )}
                  </div>
                }
              />
              <div className="bol-benef">
                <div>
                  <b>Envio por e-mail e WhatsApp</b>
                  <small>Envie o boleto ao cliente diretamente pela lista.</small>
                </div>
                <div>
                  <b>Remessa para o banco</b>
                  <small>Exporte o arquivo de remessa com os boletos.</small>
                </div>
                <div>
                  <b>Retorno do banco</b>
                  <small>Importe o arquivo de retorno para atualizar os boletos.</small>
                </div>
              </div>
            </div>
          ) : situacao || filtrando || busca ? (
            <Empty icon={<MagnifyingGlass className="ic" />} title="Nada encontrado" text="Altere os filtros ou o período para ver outros boletos." />
          ) : (
            <VazioPeriodo periodo={periodo} ultimoEm={null} oque="boleto" artigo="o" onVer={setPeriodo} icon={<Barcode className="ic" />} />
          )
        ) : null}
      >
        <>
          <TabelaResponsiva rotulo="Boletos emitidos" className="table-wrap reveal" reiniciar={`${busca}${situacao}${page}`} colunas={[...COLUNAS.filter((c) => col(c.chave)).map((c) => ({ id: c.chave, label: c.rotulo, prioridade: (c.padrao ? (["boleto", "descricao", "entidade", "vencimento", "situacao", "valor"].includes(c.chave) ? 1 : 3) : 2) as 1 | 2 | 3 })), { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" as const }] satisfies ColunaResponsiva[]}>
            <table>
              <thead>
                <tr>
                  {col("numero") && <th>N°</th>}
                  {col("boleto") && <th>Boleto</th>}
                  {col("descricao") && <th>Descrição</th>}
                  {col("entidade") && <th>Cliente</th>}
                  {col("plano") && <th>Plano de contas</th>}
                  {col("pagamento") && <th>Pagamento</th>}
                  {col("vencimento") && <th>Vencimento</th>}
                  {col("competencia") && <th>Competência</th>}
                  {col("compensacao") && <th>Compensação</th>}
                  {col("situacao") && <th>Situação</th>}
                  {col("valor") && <th className="r">Valor</th>}
                  {col("loja") && <th>Loja</th>}
                  <ThAcoes />
                </tr>
              </thead>
              <tbody>
                {itens.map((b, k) => (
                  <tr key={b.id} style={{ ["--i" as string]: k }} data-testid="linha-boleto" {...linhaClicavel(() => setVer(b.id))}>
                    {col("numero") && <td className="mono"><CelulaAbrir aoAbrir={() => setVer(b.id)}>{b.lancamento_numero}</CelulaAbrir></td>}
                    {col("boleto") && <td className="mono">{col("numero") ? b.nosso_numero : <CelulaAbrir aoAbrir={() => setVer(b.id)}>{b.nosso_numero}</CelulaAbrir>}</td>}
                    {col("descricao") && (
                      <td>
                        {b.descricao}
                        {b.parcelas > 1 && (
                          <small className="muted">
                            {" "}
                            ({b.parcela}/{b.parcelas})
                          </small>
                        )}
                      </td>
                    )}
                    {col("entidade") && (
                      <td>
                        {b.entidade_nome ? (
                          <div className="cell-name" {...iniciaisAttrs(b.entidade_nome)}>
                            <b>{b.entidade_nome}</b>
                            {b.entidade_fantasia && b.entidade_fantasia !== b.entidade_nome && <small>{b.entidade_fantasia}</small>}
                          </div>
                        ) : (
                          <span className="muted">—</span>
                        )}
                      </td>
                    )}
                    {col("plano") && (
                      <td>
                        {b.plano_conta_codigo} {b.plano_conta_nome}
                      </td>
                    )}
                    {col("pagamento") && <td>{b.forma_nome}</td>}
                    {col("vencimento") && <td className="num">{dataBRd(b.vencimento)}</td>}
                    {col("competencia") && <td className="num">{dataBRd(b.competencia)}</td>}
                    {col("compensacao") && <td className="num">{dataBRd(b.pago_em || b.data_baixa)}</td>}
                    {col("situacao") && (
                      <td>
                        <SeloBoleto situacao={b.situacao} instrucao={b.instrucao} />
                        {b.motivo && <small className="muted" style={{ display: "block" }}>{b.motivo}</small>}
                      </td>
                    )}
                    {col("valor") && <td className="r num">{brl(b.valor)}</td>}
                    {col("loja") && <td>{b.loja_nome}</td>}
                    <td>
                      <div className="row-act">
                        {podeImp && (
                          <button className="icon-btn" aria-label={`Imprimir boleto ${b.nosso_numero}`} onClick={() => setVer(b.id)} data-testid="imprimir-boleto">
                            <Printer className="ic" />
                          </button>
                        )}
                        <Popover
                          align="right"
                          trigger={({ toggle, ref, open }) => (
                            <button ref={ref} className="icon-btn" onClick={toggle} aria-expanded={open} aria-label={`Mais ações do boleto ${b.nosso_numero}`}>
                              <DotsThree className="ic" />
                            </button>
                          )}
                        >
                          {(close) => (
                            <>
                              <button className="it" onClick={() => (close(), setVer(b.id))}>
                                <Eye className="ic" />
                                {podeImp ? "Ver e imprimir" : "Ver"}
                              </button>
                              {podeEnviar && (
                                <button className="it" onClick={() => (close(), setEnvio([{ id: b.lancamento_id, numero: b.lancamento_numero }]))} data-testid="boleto-enviar-cliente">
                                  <EnvelopeSimple className="ic" />
                                  Enviar ao cliente
                                </button>
                              )}
                              <Link to="/financeiro/contas-a-receber/$id" params={{ id: b.lancamento_id }} className="it" onClick={close}>
                                <DownloadSimple className="ic" />
                                Ver recebimento
                              </Link>
                              {b.a_conferir && can("financeiro.boletos.editar") && (
                                <>
                                  <button className="it" onClick={() => (close(), naoRegistrado(b))} data-testid="boleto-conferi-nao">
                                    <ClockCounterClockwise className="ic" />
                                    Conferido: não foi registrado
                                  </button>
                                  <button className="it" onClick={() => (close(), setConferindo(b), setErroConf(""))} data-testid="boleto-conferi-sim">
                                    <ClockCounterClockwise className="ic" />
                                    Foi registrado
                                  </button>
                                </>
                              )}
                              {b.canal === "api" && (
                                <>
                                  {can("financeiro.baixar") && (
                                  <button className="it" onClick={() => (close(), consultarBanco(b))} data-testid="boleto-consultar-banco">
                                    <ClockCounterClockwise className="ic" />
                                    Consultar no banco
                                  </button>
                                  )}
                                  {b.nosso_numero && podeImp && (
                                    <button className="it" onClick={() => (close(), pdfBanco(b))} aria-disabled={baixando || undefined}>
                                      <FileArrowDown className="ic" />
                                      Baixar PDF do banco
                                    </button>
                                  )}
                                </>
                              )}
                              {can("financeiro.boletos.exportar") && b.canal !== "api" && (b.situacao === "nao_enviado" || b.instrucao) && (
                                <button className="it" onClick={() => (close(), nav({ to: "/financeiro/boletos/remessa" }))}>
                                  <FileArrowUp className="ic" />
                                  Incluir em remessa
                                </button>
                              )}
                              {can("financeiro.boletos.editar") && (b.situacao === "nao_enviado" || b.situacao === "enviado" || b.situacao === "protestado") && (
                                <button className="it" onClick={() => (close(), cancelar(b))}>
                                  <Prohibit className="ic" />
                                  Cancelar boleto
                                </button>
                              )}
                              {can("financeiro.boletos.editar") && b.canal !== "api" && b.situacao === "enviado" && !b.instrucao && (
                                <button className="it" onClick={() => (close(), protestar(b))}>
                                  <Flag className="ic" />
                                  Protestar
                                </button>
                              )}
                            </>
                          )}
                        </Popover>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </TabelaResponsiva>
          <RodapePaginacao pagina={page} total={lista.data?.total ?? 0} tamanho={registrosPorPagina} paginar={setPage} nome="boletos" extra={<b className="num">{brl(lista.data?.soma)}</b>} botaoClasse="btn ghost" numero esconder="botoes" />
        </>
      </CorpoDaLista>
      {ver && <BoletoModal id={ver} resumo={itens.find((b) => b.id === ver)} onClose={() => setVer(null)} />}
      {envio && <EnviarBoletoModal contas={envio} onClose={() => setEnvio(null)} />}
      {gerar && <GerarBoletosModal onClose={() => setGerar(false)} onDone={() => (setGerar(false), recarregar())} />}
      {conferindo && (
        <Modal
          open
          onClose={() => setConferindo(null)}
          title="Foi registrado no banco"
          footer={
            <>
              <button className="btn" onClick={() => setConferindo(null)}>Cancelar</button>
              <button className="btn primary" onClick={() => conferir(conferindo, true, codigoConf)} disabled={!codigoConf.trim()} data-testid="boleto-conferi-vincular">Vincular</button>
            </>
          }
        >
          <p className="muted">Procure o boleto no portal do banco e informe o código dele. O Nitrous o consulta no banco antes de vincular.</p>
          <Field label="Código do boleto no banco" error={erroConf}>
            <Input value={codigoConf} onChange={(e) => setCodigoConf(e.target.value)} data-testid="boleto-conferi-codigo" />
          </Field>
        </Modal>
      )}
      {node}
    </>
  );
}

function BoletoModal({ id, resumo, onClose }: { id: string; resumo?: Boleto; onClose: () => void }) {
  const podeImp = usePodeImprimir()("financeiro.boletos");
  // quem não pode imprimir não lê o documento (o servidor recusa): fica a situação, o resumo da lista e o histórico
  const det = useQuery({ queryKey: ["boleto", id], queryFn: () => api.call(api.client.GET("/financeiro/boletos/{id}", { params: { path: { id } } })), enabled: podeImp });
  const eventos = useQuery({ queryKey: ["boleto", id, "eventos"], queryFn: () => api.call(api.client.GET("/financeiro/boletos/{id}/eventos", { params: { path: { id } } })) });
  return (
    <Modal
      open
      wide
      onClose={onClose}
      title={det.data || resumo ? `Boleto ${(det.data ?? resumo)?.nosso_numero}` : "Boleto"}
      footer={
        <>
          <button className="btn ghost" onClick={onClose}>
            Fechar
          </button>
          {podeImp && (
            <button className="btn primary" onClick={() => imprimirOuEscolher(() => {
              const elemento = document.querySelector('[data-testid="boleto-documento"]');
              const estilos = Array.from(document.styleSheets).flatMap(s => { try { return Array.from(s.cssRules, r => r.cssText); } catch { /* melhor-esforço: folha de estilo de outra origem não deixa ler as regras: segue sem elas */ return []; } }).join("\n");
              const html = `<!doctype html><html lang="pt-BR"><meta charset="utf-8"><title>Boleto</title><style>${estilos}
@media print { body > .bol-doc { display: block !important; } @page { size: A4; margin: 12mm; } }</style><body>${elemento?.outerHTML ?? ""}</body></html>`;
              return { arquivo: new File([html], "boleto.html", { type: "text/html" }) };
            })} disabled={!det.data} data-testid="imprimir">
              <Printer className="ic" />
              Imprimir
            </button>
          )}
        </>
      }
    >
      {!podeImp ? (
        <>
          {resumo && <SituacaoDoBoleto b={resumo} />}
          <p className="muted" data-testid="boleto-sem-impressao">
            Você não tem permissão para imprimir este boleto, por isso o documento não é mostrado.
          </p>
        </>
      ) : det.isError && !det.data ? (
        <ErroCarregar q={det} oque="o boleto" />
      ) : det.isLoading || !det.data ? (
        <Spinner />
      ) : (
        <>
          <div className="no-print">
            <AvisoHomologacao texto={det.data.homologado ? undefined : "O layout deste banco ainda não foi conferido com arquivo real. Imprima e confira o código de barras no internet banking antes de entregar ao cliente."} />
            <SituacaoDoBoleto b={det.data} />
          </div>
          <BoletoDocumento d={det.data} />
        </>
      )}
      {estadoDaLista(eventos, false) === "erro" ? (
        <div className="no-print">
          <ErroCarregar q={eventos} oque="o histórico do boleto" />
        </div>
      ) : (eventos.data?.length ?? 0) > 0 && (
        <div className="no-print">
          <h3 style={{ fontSize: 13, margin: "8px 0 6px" }}>
            <ClockCounterClockwise className="ic sm" /> Histórico
          </h3>
          <ul className="fin-timeline">
            {eventos.data?.map((e) => (
              <li key={e.id}>
                {NOME_EVENTO[e.acao] ?? e.acao}
                <small>
                  {e.ator_nome} · {fmtDataHoraSeg(e.criado_em)}
                </small>
              </li>
            ))}
          </ul>
        </div>
      )}
    </Modal>
  );
}

function SituacaoDoBoleto({ b }: { b: Boleto }) {
  return (
    <div style={{ display: "flex", gap: 10, alignItems: "center", flexWrap: "wrap", marginBottom: 8 }}>
      <SeloBoleto situacao={b.situacao} instrucao={b.instrucao} />
      <span className="muted">
        Recebimento nº {b.lancamento_numero} · {b.forma_nome}
      </span>
    </div>
  );
}

const NOME_EVENTO: Record<string, string> = {
  gerado: "Boleto gerado",
  cancelado: "Boleto cancelado",
  protesto_solicitado: "Protesto solicitado",
  remessa_entrada: "Enviado ao banco na remessa",
  remessa_baixa: "Pedido de baixa enviado na remessa",
  remessa_protesto: "Pedido de protesto enviado na remessa",
  pago: "Pagamento baixado pelo retorno",
  pago_parcial: "Pagamento parcial baixado pelo retorno; o boleto continua registrado pelo restante",
  pagamento_estornado: "Baixa do pagamento estornada",
  retorno_confirmada: "Registro confirmado pelo banco",
  retorno_rejeitada: "Rejeitado pelo banco",
  retorno_baixada: "Baixado pelo banco",
  retorno_protestada: "Protesto confirmado pelo banco",
};

function GerarBoletosModal({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
  const toast = useToast();
  const [sel, setSel] = useState<string[]>([]);
  const [erros, setErros] = useState<{ lancamento_id: string; mensagem: string }[]>([]);
  const [ocupado, setOcupado] = useState(false);
  const { confirm, node: confirmacao } = useConfirm();
  const lista = useQuery({ queryKey: ["boletos", "elegiveis"], queryFn: () => api.call(api.client.GET("/financeiro/boletos/elegiveis", { params: { query: { per_page: 100 } } })) });
  const itens = lista.data?.items ?? [];
  const livres = itens.filter((i) => !i.aviso);
  const gerar = async () => {
    setOcupado(true);
    try {
      const r = await api.call(api.client.POST("/financeiro/boletos", { body: { lancamento_ids: sel } }));
      // MP-04d: conta com link de pagamento ativo pede confirmação; só essas vão de novo
      const comLink = r.erros.filter((e) => e.codigo === "link-pagamento-ativo");
      // cada conta com o aviso do servidor: «link ativo» e «já recebeu pelo link, sem baixa» são riscos diferentes
      const pergunta = comLink.map((e) => <span key={e.lancamento_id} style={{ display: "block", marginBottom: 8 }}>{e.mensagem}</span>);
      if (comLink.length && (await confirm("Gerar mesmo assim?", pergunta, "Gerar mesmo assim", true))) {
        const segunda = await api
          .call(api.client.POST("/financeiro/boletos", { body: { lancamento_ids: comLink.map((e) => e.lancamento_id), confirmar_link_pagamento_ativo: true } }))
          .catch((e) => ({ gerados: [], erros: comLink.map((x) => ({ ...x, mensagem: msgErroSimples(e) })) }));
        r.gerados = [...r.gerados, ...segunda.gerados];
        r.erros = [...r.erros.filter((e) => e.codigo !== "link-pagamento-ativo"), ...segunda.erros];
      }
      if (r.erros.length) {
        setErros(r.erros);
        setSel(sel.filter((id) => r.erros.some((e) => e.lancamento_id === id)));
        toast(`${r.gerados.length} ${plural(r.gerados.length, "boleto gerado", "boletos gerados")} · ${r.erros.length} com problema`, "erro");
        lista.refetch();
        if (r.gerados.length === 0) return;
      } else {
        toast(`${r.gerados.length} ${plural(r.gerados.length, "boleto gerado", "boletos gerados")}`);
      }
      onDone();
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    } finally {
      setOcupado(false);
    }
  };
  return (
    <Modal
      open
      wide
      onClose={onClose}
      title="Gerar boletos"
      footer={
        <>
          <button className="btn ghost" onClick={onClose}>
            Cancelar
          </button>
          <button className="btn primary" disabled={sel.length === 0 || ocupado} onClick={gerar} data-testid="confirmar-gerar-boletos">
            Gerar {sel.length || ""} {plural(sel.length, "boleto", "boletos")}
          </button>
        </>
      }
    >
      <p className="muted" style={{ margin: 0 }}>
        Contas a receber em aberto cuja forma de pagamento emite boletos e que ainda não têm boleto. O valor do boleto é o saldo do recebimento.
      </p>
      {erros.length > 0 && (
        <ul className="bol-pend" data-testid="erros-gerar">
          {erros.map((e) => (
            <li key={e.lancamento_id}>{e.mensagem}</li>
          ))}
        </ul>
      )}
      <CorpoDaLista
        q={lista}
        oque="os recebimentos"
        vazio={itens.length === 0 ? <Empty title="Nada para gerar" text="Nenhum recebimento em aberto com forma de pagamento de boleto e sem boleto. Configure o boleto na forma de pagamento (Financeiro › Contas, plano e categorias) e lance o recebimento." /> : null}
      >
        <div className="table-wrap">
          <table aria-label="Gerar boletos">
            <thead>
              <tr>
                <th style={{ width: 36 }}>
                  <input type="checkbox" aria-label="Selecionar todos" checked={livres.length > 0 && sel.length === livres.length} onChange={(e) => setSel(e.target.checked ? livres.map((i) => i.id) : [])} />
                </th>
                <th>Nº</th>
                <th>Descrição</th>
                <th>Cliente</th>
                <th>Vencimento</th>
                <th className="r">Saldo</th>
              </tr>
            </thead>
            <tbody>
              {itens.map((i) => (
                <tr key={i.id} data-testid="linha-elegivel">
                  <td>
                    <input type="checkbox" disabled={!!i.aviso} aria-label={`Selecionar recebimento ${i.numero}`} checked={sel.includes(i.id)} onChange={(e) => setSel(e.target.checked ? [...sel, i.id] : sel.filter((x) => x !== i.id))} />
                  </td>
                  <td className="mono">{i.numero}</td>
                  <td>
                    {i.descricao}
                    {i.parcelas > 1 && (
                      <small className="muted">
                        {" "}
                        ({i.parcela}/{i.parcelas})
                      </small>
                    )}
                    {i.aviso && <span className="bol-aviso-linha">{i.aviso}</span>}
                  </td>
                  <td>{i.entidade_nome || <span className="muted">—</span>}</td>
                  <td className="num">{dataBRd(i.vencimento)}</td>
                  <td className="r num">{brl(i.saldo)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </CorpoDaLista>
      {confirmacao}
    </Modal>
  );
}
