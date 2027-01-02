import { ehListaTexto, usePrefLocal } from "../../lib/prefs-local";
import { RodapePaginacao } from "../../ui/Paginacao";
import { TabelaResponsiva, type ColunaResponsiva } from "../../ui/ListaCartoes";
import { Barcode, ClockCounterClockwise, DotsThree, DownloadSimple, EnvelopeSimple, Eye, FileArrowDown, FileArrowUp, Flag, Funnel, MagnifyingGlass, Plus, Prohibit, Printer, X } from "@phosphor-icons/react";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy } from "react";
import { brl, iniciaisAttrs, plural } from "../../lib/format";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { Empty, Field, Input, Modal, Popover, Spinner, ThAcoes } from "../../ui/ui";
import { gatilhoMais } from "../../ui/GatilhoMais";
import { ColunasMenu } from "../../ui/ColunasMenu";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { CelulaAbrir } from "../../ui/LinkLinha";
import { EnviarBoletoModal } from "./BoletoEnvio";
import { CampoPlanoConta, CamposConta } from "./CamposConta";
import { AvisoHomologacao, BoletoDocumento, SeloBoleto, SITUACAO_BOLETO, type Boleto } from "./boletoComum";
import { contasDoPlano, dataBRd, EntidadeEscolhida, FinTabs, OQUE, PeriodoPicker, VazioPeriodo } from "./comum";
import { fmtDataHoraSeg } from "../../lib/datas";
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";
import { imprimirBoletoDocumento, NOME_EVENTO_BOLETO, useBoletoDetalhe, useBoletosTela, useGerarBoletos } from "./boletosRegras";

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

const BoletosCelular = lazy(() => import("./celular/BoletosCelular"));

export function BoletosLista() {
  return <VistaPorModo celular={<BoletosCelular />} mesa={<BoletosListaDeMesa />} />;
}

function BoletosListaDeMesa() {
  const nav = useNavigate();
  const [colunas, setColunas] = usePrefLocal<string[]>("fin-boletos-colunas", COLUNAS_PADRAO, ehListaTexto);
  const t = useBoletosTela({ carregarApoio: true });

  const alternarColuna = (chave: string) => {
    const novo = colunas.includes(chave) ? colunas.filter((c) => c !== chave) : [...colunas, chave];
    setColunas(novo);
  };
  const col = (chave: string) => colunas.includes(chave);

  const itens = t.lista.data?.items ?? [];
  const resumo = t.lista.data?.resumo ?? [];
  const vazioTotal = !t.lista.isLoading && itens.length === 0 && !t.busca && !t.filtrando && !t.situacao;

  return (
    <>
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">Financeiro</div>
          <h1>Boletos emitidos</h1>
        </div>
        <div className="actions">
          <Popover align="right" trigger={gatilhoMais({ testid: "mais-acoes-boletos" })}>
            {(close) => (
              <>
                {t.can("financeiro.boletos.exportar") && (
                  <Link to="/financeiro/boletos/remessa" className="it" onClick={close}>
                    <FileArrowUp className="ic" />
                    Exportar remessa
                  </Link>
                )}
                {t.can("financeiro.boletos.importar") && (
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
          <PeriodoPicker valor={t.periodo} onChange={(p) => (t.setPeriodo(p), t.setPage(1))} proximo />
          {t.can("financeiro.boletos.criar") && (
            <button className="btn" onClick={() => t.setGerar(true)} data-testid="gerar-boletos">
              <Barcode className="ic" />
              Gerar boletos
            </button>
          )}
          {t.can("financeiro.receber.criar") && (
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
            <button
              key={r.situacao}
              aria-pressed={t.situacao === r.situacao}
              onClick={() => (t.setSituacao(t.situacao === r.situacao ? "" : r.situacao), t.setPage(1))}
              data-testid={`resumo-${r.situacao}`}
            >
              <span>{SITUACAO_BOLETO[r.situacao]?.rotulo ?? r.situacao}</span>
              <b>{brl(r.valor)}</b>
              <small className="muted">
                {r.quantidade} {plural(r.quantidade, "boleto", "boletos")}
              </small>
            </button>
          ))}
        </div>
      )}

      <div className="toolbar reveal">
        <CampoBusca
          valor={t.q}
          aoMudar={t.setQ}
          rotulo="Buscar boleto"
          data-testid="busca-boleto"
          placeholder="Descrição, cliente, nº do boleto"
          sugestoes={{
            buscar: async (texto, signal) => (await t.consultar(texto, 1, MAX_SUGESTOES, signal)).items ?? [],
            linha: (b) => ({
              titulo: b.descricao,
              detalhe: [b.entidade_nome, b.nosso_numero, `vencimento ${dataBRd(b.vencimento)}`].filter(Boolean).join(" · "),
              colunas: [{ titulo: "Valor", valor: brl(b.valor) }],
            }),
            abrir: (b) => t.setVer(b.id),
          }}
        />
        <button className={`chip ${t.filtrando ? "on" : ""}`} onClick={() => t.setAvancada(!t.avancada)} aria-expanded={t.avancada}>
          <Funnel className="ic" />
          Busca avançada
        </button>
        {(t.filtrando || t.situacao) && (
          <button className="chip" onClick={t.limpar}>
            <X className="ic" />
            Limpar filtros
          </button>
        )}
      </div>

      {t.avancada && (
        <div className="fin-busca reveal">
          <ErroApoio
            consultas={[
              [t.plano, OQUE.plano],
              [t.centros, OQUE.centros],
              [t.formas, OQUE.formas],
              [t.contas, OQUE.contas],
            ]}
          />
          <div className="fgrid g4">
            <Field label="Cód. interno">
              <Input inputMode="numeric" value={t.form.numero} onChange={(e) => t.setForm({ ...t.form, numero: e.target.value })} />
            </Field>
            <Field label="Nº boleto">
              <Input value={t.form.nosso} onChange={(e) => t.setForm({ ...t.form, nosso: e.target.value })} />
            </Field>
            <Field label="Descrição" span={2}>
              <Input value={t.form.descricao} onChange={(e) => t.setForm({ ...t.form, descricao: e.target.value })} />
            </Field>
            <CampoPlanoConta valor={t.form} onChange={t.setForm} contas={contasDoPlano(t.plano.data, "receber")} />
            <Field como="grupo" label="Cliente" span={2}>
              <EntidadeEscolhida
                tipo="cliente"
                escolhida={t.form.clienteId ? { nome: t.form.clienteNome } : null}
                onPick={(p) => t.setForm({ ...t.form, clienteId: p.id, clienteNome: p.nome })}
                onLimpar={() => t.setForm({ ...t.form, clienteId: "", clienteNome: "" })}
                rotulo="Limpar"
              />
            </Field>
            <CamposConta
              valor={t.form}
              onChange={t.setForm}
              situacoes={Object.entries(SITUACAO_BOLETO).map(([value, s]) => ({ value, label: s.rotulo }))}
              contas={t.contas.data?.items ?? []}
              centros={t.centros.data ?? []}
              formas={(t.formas.data ?? []).filter((f) => f.emite_boleto)}
              rotuloForma="Forma de recebimento"
              nfse
            />
          </div>
          <div className="acts">
            <button className="btn ghost" onClick={t.limpar}>
              Limpar
            </button>
            <button className="btn primary" onClick={t.aplicar}>
              Buscar
            </button>
          </div>
        </div>
      )}

      <AvisoAtualizar q={t.lista} />
      <CorpoDaLista
        q={t.lista}
        oque="os boletos"
        vazio={
          itens.length === 0 ? (
            vazioTotal ? (
              <div className="reveal" data-testid="boletos-vazio">
                <Empty
                  icon={<Barcode className="ic" />}
                  title="Nenhum boleto emitido"
                  text="Os boletos são gerados a partir dos recebimentos com forma de pagamento boleto. Aqui é possível imprimir, enviar ao cliente e enviar e receber arquivos do banco."
                  action={
                    <div style={{ display: "flex", flexWrap: "wrap", justifyContent: "center", gap: 8, marginTop: 8 }}>
                      {t.can("financeiro.receber.criar") && (
                        <Link to="/financeiro/contas-a-receber/novo" className="btn primary">
                          <Plus className="ic" />
                          Novo boleto
                        </Link>
                      )}
                      {t.can("financeiro.boletos.criar") && (
                        <button className="btn" onClick={() => t.setGerar(true)}>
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
            ) : t.situacao || t.filtrando || t.busca ? (
              <Empty icon={<MagnifyingGlass className="ic" />} title="Nada encontrado" text="Altere os filtros ou o período para ver outros boletos." />
            ) : (
              <VazioPeriodo periodo={t.periodo} ultimoEm={null} oque="boleto" artigo="o" onVer={t.setPeriodo} icon={<Barcode className="ic" />} />
            )
          ) : null
        }
      >
        <>
          <TabelaResponsiva
            rotulo="Boletos emitidos"
            className="table-wrap reveal"
            reiniciar={`${t.busca}${t.situacao}${t.page}`}
            colunas={[
              ...COLUNAS.filter((c) => col(c.chave)).map((c) => ({
                id: c.chave,
                label: c.rotulo,
                prioridade: (c.padrao ? (["boleto", "descricao", "entidade", "vencimento", "situacao", "valor"].includes(c.chave) ? 1 : 3) : 2) as 1 | 2 | 3,
              })),
              { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" as const },
            ] satisfies ColunaResponsiva[]}
          >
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
                  <tr key={b.id} style={{ ["--i" as string]: k }} data-testid="linha-boleto" {...linhaClicavel(() => t.setVer(b.id))}>
                    {col("numero") && (
                      <td className="mono">
                        <CelulaAbrir aoAbrir={() => t.setVer(b.id)}>{b.lancamento_numero}</CelulaAbrir>
                      </td>
                    )}
                    {col("boleto") && <td className="mono">{col("numero") ? b.nosso_numero : <CelulaAbrir aoAbrir={() => t.setVer(b.id)}>{b.nosso_numero}</CelulaAbrir>}</td>}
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
                        {b.motivo && (
                          <small className="muted" style={{ display: "block" }}>
                            {b.motivo}
                          </small>
                        )}
                      </td>
                    )}
                    {col("valor") && <td className="r num">{brl(b.valor)}</td>}
                    {col("loja") && <td>{b.loja_nome}</td>}
                    <td>
                      <div className="row-act">
                        {t.podeImp && (
                          <button className="icon-btn" aria-label={`Imprimir boleto ${b.nosso_numero}`} onClick={() => t.setVer(b.id)} data-testid="imprimir-boleto">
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
                              <button className="it" onClick={() => (close(), t.setVer(b.id))}>
                                <Eye className="ic" />
                                {t.podeImp ? "Ver e imprimir" : "Ver"}
                              </button>
                              {t.podeEnviar && (
                                <button className="it" onClick={() => (close(), t.setEnvio([{ id: b.lancamento_id, numero: b.lancamento_numero }]))} data-testid="boleto-enviar-cliente">
                                  <EnvelopeSimple className="ic" />
                                  Enviar ao cliente
                                </button>
                              )}
                              <Link to="/financeiro/contas-a-receber/$id" params={{ id: b.lancamento_id }} className="it" onClick={close}>
                                <DownloadSimple className="ic" />
                                Ver recebimento
                              </Link>
                              {b.a_conferir && t.can("financeiro.boletos.editar") && (
                                <>
                                  <button className="it" onClick={() => (close(), void t.naoRegistrado(b))} data-testid="boleto-conferi-nao">
                                    <ClockCounterClockwise className="ic" />
                                    Conferido: não foi registrado
                                  </button>
                                  <button className="it" onClick={() => (close(), t.setConferindo(b), t.setErroConf(""))} data-testid="boleto-conferi-sim">
                                    <ClockCounterClockwise className="ic" />
                                    Foi registrado
                                  </button>
                                </>
                              )}
                              {b.canal === "api" && (
                                <>
                                  {t.can("financeiro.baixar") && (
                                    <button className="it" onClick={() => (close(), void t.consultarBanco(b))} data-testid="boleto-consultar-banco">
                                      <ClockCounterClockwise className="ic" />
                                      Consultar no banco
                                    </button>
                                  )}
                                  {b.nosso_numero && t.podeImp && (
                                    <button className="it" onClick={() => (close(), void t.pdfBanco(b))} aria-disabled={t.baixando || undefined}>
                                      <FileArrowDown className="ic" />
                                      Baixar PDF do banco
                                    </button>
                                  )}
                                </>
                              )}
                              {t.can("financeiro.boletos.exportar") && b.canal !== "api" && (b.situacao === "nao_enviado" || b.instrucao) && (
                                <button className="it" onClick={() => (close(), void nav({ to: "/financeiro/boletos/remessa" }))}>
                                  <FileArrowUp className="ic" />
                                  Incluir em remessa
                                </button>
                              )}
                              {t.can("financeiro.boletos.editar") && (b.situacao === "nao_enviado" || b.situacao === "enviado" || b.situacao === "protestado") && (
                                <button className="it" onClick={() => (close(), void t.cancelar(b))}>
                                  <Prohibit className="ic" />
                                  Cancelar boleto
                                </button>
                              )}
                              {t.can("financeiro.boletos.editar") && b.canal !== "api" && b.situacao === "enviado" && !b.instrucao && (
                                <button className="it" onClick={() => (close(), void t.protestar(b))}>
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
          <RodapePaginacao pagina={t.page} total={t.lista.data?.total ?? 0} tamanho={t.registrosPorPagina} paginar={t.setPage} nome="boletos" extra={<b className="num">{brl(t.lista.data?.soma)}</b>} botaoClasse="btn ghost" numero esconder="botoes" />
        </>
      </CorpoDaLista>
      {t.ver && <BoletoModal id={t.ver} resumo={itens.find((b) => b.id === t.ver)} onClose={() => t.setVer(null)} />}
      {t.envio && <EnviarBoletoModal contas={t.envio} onClose={() => t.setEnvio(null)} />}
      {t.gerar && <GerarBoletosModal onClose={() => t.setGerar(false)} onDone={() => (t.setGerar(false), t.recarregar())} />}
      {t.conferindo && (
        <Modal
          open
          onClose={() => {
            t.setConferindo(null);
            t.setCodigoConf("");
            t.setErroConf("");
          }}
          title="Foi registrado no banco"
          footer={
            <>
              <button
                className="btn"
                onClick={() => {
                  t.setConferindo(null);
                  t.setCodigoConf("");
                  t.setErroConf("");
                }}
              >
                Cancelar
              </button>
              <button
                className="btn primary"
                onClick={() => void t.conferir(t.conferindo!, true, t.codigoConf)}
                disabled={!t.codigoConf.trim() || t.conferindoEmissao}
                data-testid="boleto-conferi-vincular"
              >
                Vincular
              </button>
            </>
          }
        >
          <p className="muted">Procure o boleto no portal do banco e informe o código dele. O Nitrous o consulta no banco antes de vincular.</p>
          <Field label="Código do boleto no banco" error={t.erroConf}>
            <Input value={t.codigoConf} onChange={(e) => t.setCodigoConf(e.target.value)} data-testid="boleto-conferi-codigo" />
          </Field>
        </Modal>
      )}
      {t.confirmNode}
    </>
  );
}

function BoletoModal({ id, resumo, onClose }: { id: string; resumo?: Boleto; onClose: () => void }) {
  const { podeImp, det, eventos } = useBoletoDetalhe(id);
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
            <button className="btn primary" onClick={imprimirBoletoDocumento} disabled={!det.data} data-testid="imprimir">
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
            <AvisoHomologacao
              texto={
                det.data.homologado
                  ? undefined
                  : "O layout deste banco ainda não foi conferido com arquivo real. Imprima e confira o código de barras no internet banking antes de entregar ao cliente."
              }
            />
            <SituacaoDoBoleto b={det.data} />
          </div>
          <BoletoDocumento d={det.data} />
        </>
      )}
      {estadoDaLista(eventos, false) === "erro" ? (
        <div className="no-print">
          <ErroCarregar q={eventos} oque="o histórico do boleto" />
        </div>
      ) : (
        (eventos.data?.length ?? 0) > 0 && (
          <div className="no-print">
            <h3 style={{ fontSize: 13, margin: "8px 0 6px" }}>
              <ClockCounterClockwise className="ic sm" /> Histórico
            </h3>
            <ul className="fin-timeline">
              {eventos.data?.map((e) => (
                <li key={e.id}>
                  {NOME_EVENTO_BOLETO[e.acao] ?? e.acao}
                  <small>
                    {e.ator_nome} · {fmtDataHoraSeg(e.criado_em)}
                  </small>
                </li>
              ))}
            </ul>
          </div>
        )
      )}
    </Modal>
  );
}

export function SituacaoDoBoleto({ b }: { b: Boleto }) {
  return (
    <div style={{ display: "flex", gap: 10, alignItems: "center", flexWrap: "wrap", marginBottom: 8 }}>
      <SeloBoleto situacao={b.situacao} instrucao={b.instrucao} />
      <span className="muted">
        Recebimento nº {b.lancamento_numero} · {b.forma_nome}
      </span>
    </div>
  );
}

function GerarBoletosModal({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
  const g = useGerarBoletos(onDone);
  const fechar = () => {
    g.limpar();
    onClose();
  };
  return (
    <Modal
      open
      wide
      onClose={fechar}
      title="Gerar boletos"
      footer={
        <>
          <button className="btn ghost" onClick={fechar}>
            Cancelar
          </button>
          <button
            className="btn primary"
            disabled={g.sel.length === 0 || g.ocupado}
            onClick={() =>
              void g.gerarComConfirmacao((comLink) =>
                comLink.map((e) => (
                  <span key={e.lancamento_id} style={{ display: "block", marginBottom: 8 }}>
                    {e.mensagem}
                  </span>
                )),
              )
            }
            data-testid="confirmar-gerar-boletos"
          >
            Gerar {g.sel.length || ""} {plural(g.sel.length, "boleto", "boletos")}
          </button>
        </>
      }
    >
      <p className="muted" style={{ margin: 0 }}>
        Contas a receber em aberto cuja forma de pagamento emite boletos e que ainda não têm boleto. O valor do boleto é o saldo do recebimento.
      </p>
      {g.erros.length > 0 && (
        <ul className="bol-pend" data-testid="erros-gerar">
          {g.erros.map((e) => (
            <li key={e.lancamento_id}>{e.mensagem}</li>
          ))}
        </ul>
      )}
      <CorpoDaLista
        q={g.lista}
        oque="os recebimentos"
        vazio={
          g.itens.length === 0 ? (
            <Empty
              title="Nada para gerar"
              text="Nenhum recebimento em aberto com forma de pagamento de boleto e sem boleto. Configure o boleto na forma de pagamento (Financeiro › Contas, plano e categorias) e lance o recebimento."
            />
          ) : null
        }
      >
        <div className="table-wrap">
          <table aria-label="Gerar boletos">
            <thead>
              <tr>
                <th style={{ width: 36 }}>
                  <input
                    type="checkbox"
                    aria-label="Selecionar todos"
                    checked={g.livres.length > 0 && g.sel.length === g.livres.length}
                    onChange={(e) => g.setSel(e.target.checked ? g.livres.map((i) => i.id) : [])}
                  />
                </th>
                <th>Nº</th>
                <th>Descrição</th>
                <th>Cliente</th>
                <th>Vencimento</th>
                <th className="r">Saldo</th>
              </tr>
            </thead>
            <tbody>
              {g.itens.map((i) => (
                <tr key={i.id} data-testid="linha-elegivel">
                  <td>
                    <input
                      type="checkbox"
                      disabled={!!i.aviso}
                      aria-label={`Selecionar recebimento ${i.numero}`}
                      checked={g.sel.includes(i.id)}
                      onChange={(e) => g.setSel(e.target.checked ? [...g.sel, i.id] : g.sel.filter((x) => x !== i.id))}
                    />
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
      {g.confirmacao}
    </Modal>
  );
}
