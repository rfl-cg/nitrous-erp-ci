import { ArrowLeft, CheckCircle, DownloadSimple, FileText, MagnifyingGlass } from "@phosphor-icons/react";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { ErroApoio, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { Link } from "@tanstack/react-router";
import { lazy } from "react";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { brl, dataHoraBR, plural } from "../../lib/format";
import { Empty, Field, Input, Select, ThAcoes } from "../../ui/ui";
import { AvisoHomologacao, BancosCompativeis, ComoFunciona, MOVIMENTO, SeloBoleto } from "./boletoComum";
import { contasDoPlano, dataBRd, EntidadeEscolhida, FinTabs, OQUE } from "./comum";
import { SelectBusca } from "../../ui/SelectBusca";
import { movimentoDeBoleto, resumoBuscaRemessa, SITUACOES_REMESSA, useBoletoRemessa } from "./boletosRegras";

const BoletoRemessaCelular = lazy(() => import("./celular/BoletoRemessaCelular"));

export function BoletoRemessa() {
  return <VistaPorModo celular={<BoletoRemessaCelular />} mesa={<BoletoRemessaDeMesa />} />;
}

function BoletoRemessaDeMesa() {
  const r = useBoletoRemessa({ carregarPlano: true });
  const passos = ["Filtre os boletos", "Marque e gere o arquivo", "Envie ao banco"];

  return (
    <>
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">
            <Link to="/financeiro/boletos" className="back">
              <ArrowLeft className="ic sm" /> Boletos emitidos
            </Link>
          </div>
          <h1>Exportar remessa</h1>
          <div className="sub">Arquivo com os dados dos boletos para registro no banco.</div>
        </div>
      </div>
      <FinTabs />
      <ol className="stepper reveal" aria-label="Etapas" style={{ gridTemplateColumns: "repeat(3, 1fr)" }}>
        {passos.map((p, i) => (
          <li key={p} className={i + 1 < r.passo ? "feito" : i + 1 === r.passo ? "atual" : ""}>
            <span>{i + 1 < r.passo ? <CheckCircle className="ic" weight="fill" /> : i + 1}</span>
            {p}
          </li>
        ))}
      </ol>

      <div className="bol-pagina">
        <div>
          {r.passo === 1 && (
            <>
              <section className="fsec reveal">
                <header>
                  <h2>Selecione os boletos da remessa</h2>
                  <p>Filtre pela situação, pela forma de pagamento e pelo período. Na próxima etapa, marque os que serão incluídos no arquivo.</p>
                </header>
                {r.formas.isError && r.formas.dataUpdatedAt === 0 ? (
                  <ErroCarregar q={r.formas} oque="as formas de pagamento" />
                ) : (
                  r.formas.data.length === 0 &&
                  !r.formas.isLoading && (
                    <Empty
                      title="Nenhuma forma de pagamento emite boletos"
                      text="Em Financeiro › Contas, plano e categorias › Formas de pagamento, ative “Emitir boletos” numa forma de modalidade Boleto e configure o banco."
                    />
                  )
                )}
                <ErroApoio consultas={[[r.plano, OQUE.plano]]} />
                <div className="fgrid g4">
                  <Field label="Situação do boleto" req>
                    <Select
                      value={r.form.situacao}
                      onChange={(e) => r.setForm({ ...r.form, situacao: e.target.value })}
                      options={SITUACOES_REMESSA.filter((s) => s.value !== "")}
                      placeholder="Todas"
                      data-testid="remessa-situacao"
                    />
                  </Field>
                  <Field label="Forma de pagamento" req error={r.erro && !r.form.forma ? r.erro : undefined} hint="Só traz as formas configuradas como boleto">
                    <Select
                      value={r.form.forma}
                      onChange={(e) => r.setForm({ ...r.form, forma: e.target.value })}
                      placeholder="Selecione"
                      options={r.formas.data.map((f) => ({ value: f.id, label: f.nome }))}
                      data-testid="remessa-forma"
                    />
                  </Field>
                  <Field label="Vencimento de" req>
                    <Input type="date" value={r.form.de} onChange={(e) => r.setForm({ ...r.form, de: e.target.value })} data-testid="remessa-de" />
                  </Field>
                  <Field label="Vencimento até" req>
                    <Input type="date" value={r.form.ate} onChange={(e) => r.setForm({ ...r.form, ate: e.target.value })} data-testid="remessa-ate" />
                  </Field>
                  <Field label="Competência de">
                    <Input type="date" value={r.form.compDe} onChange={(e) => r.setForm({ ...r.form, compDe: e.target.value })} />
                  </Field>
                  <Field label="Competência até">
                    <Input type="date" value={r.form.compAte} onChange={(e) => r.setForm({ ...r.form, compAte: e.target.value })} />
                  </Field>
                  <Field label="Plano de contas">
                    <SelectBusca
                      value={r.form.plano}
                      onChange={(e) => r.setForm({ ...r.form, plano: e.target.value })}
                      placeholder="Todos"
                      options={contasDoPlano(r.plano.data, "receber").map((p) => ({ value: p.id, label: `${p.codigo} ${p.nome}` }))}
                    />
                  </Field>
                  <Field como="grupo" label="Cliente">
                    <EntidadeEscolhida
                      tipo="cliente"
                      escolhida={r.form.clienteId ? { nome: r.form.clienteNome } : null}
                      onPick={(p) => r.setForm({ ...r.form, clienteId: p.id, clienteNome: p.nome })}
                      onLimpar={() => r.setForm({ ...r.form, clienteId: "", clienteNome: "" })}
                      rotulo="Limpar cliente"
                    />
                  </Field>
                  <Field label="Valor de">
                    <Input inputMode="decimal" value={r.form.valorDe} onChange={(e) => r.setForm({ ...r.form, valorDe: e.target.value })} />
                  </Field>
                  <Field label="Valor até">
                    <Input inputMode="decimal" value={r.form.valorAte} onChange={(e) => r.setForm({ ...r.form, valorAte: e.target.value })} />
                  </Field>
                </div>
                <div className="acts" style={{ display: "flex", gap: 8, justifyContent: "flex-end", marginTop: 12 }}>
                  <button className="btn ghost" onClick={r.limparFiltros}>
                    Limpar
                  </button>
                  <button className="btn primary" onClick={r.buscar} data-testid="remessa-buscar">
                    <MagnifyingGlass className="ic" />
                    Buscar
                  </button>
                </div>
              </section>
              <Historico historico={r.historico} onBaixar={r.baixarRemessa} baixando={r.baixando} />
            </>
          )}

          {r.passo === 2 && (
            <section className="fsec reveal">
              <header>
                <h2>Marque e gere o arquivo</h2>
                <p>
                  {r.lista.isLoading
                    ? "Buscando…"
                    : estadoDaLista(r.lista, false) === "erro"
                      ? "A busca dos boletos falhou."
                      : `${resumoBuscaRemessa(r.itens.length, r.elegiveis.length)} Marque os boletos a incluir no arquivo.`}
                </p>
              </header>
              <CorpoDaLista
                q={r.lista}
                oque="os boletos"
                vazio={r.itens.length === 0 ? <Empty title="Nenhum boleto com esses filtros" text="Volte e altere a situação, a forma de pagamento ou o período de vencimento." /> : null}
              >
                <>
                  <TabelaResponsiva
                    rotulo="Selecione os boletos da remessa"
                    className="table-wrap"
                    colunas={[
                      { id: "selecao", label: "Seleção", prioridade: 1, papel: "selecao" },
                      { id: "boleto", label: "Boleto", prioridade: 1 },
                      { id: "cliente", label: "Cliente", prioridade: 1 },
                      { id: "vencimento", label: "Vencimento", prioridade: 1 },
                      { id: "situacao", label: "Situação", prioridade: 1 },
                      { id: "vai", label: "Enviado como", prioridade: 1 },
                      { id: "valor", label: "Valor", prioridade: 1 },
                    ]}
                  >
                    <table>
                      <thead>
                        <tr>
                          <th style={{ width: 36 }}>
                            <input
                              type="checkbox"
                              aria-label="Marcar todos"
                              checked={r.elegiveis.length > 0 && r.sel.length === r.elegiveis.length}
                              onChange={(e) => r.setSel(e.target.checked ? r.elegiveis.map((b) => b.id) : [])}
                              data-testid="remessa-marcar-todos"
                            />
                          </th>
                          <th>Boleto</th>
                          <th>Cliente</th>
                          <th>Vencimento</th>
                          <th>Situação</th>
                          <th>Enviado como</th>
                          <th className="r">Valor</th>
                        </tr>
                      </thead>
                      <tbody>
                        {r.itens.map((b) => {
                          const mov = movimentoDeBoleto(b);
                          return (
                            <tr key={b.id} data-testid="linha-remessa">
                              <td>
                                <input
                                  type="checkbox"
                                  disabled={!mov}
                                  aria-label={`Marcar boleto ${b.nosso_numero}`}
                                  checked={r.sel.includes(b.id)}
                                  onChange={(e) => r.setSel(e.target.checked ? [...r.sel, b.id] : r.sel.filter((x) => x !== b.id))}
                                />
                              </td>
                              <td className="mono">{b.nosso_numero}</td>
                              <td>{b.entidade_nome}</td>
                              <td className="num">{dataBRd(b.vencimento)}</td>
                              <td>
                                <SeloBoleto situacao={b.situacao} />
                              </td>
                              <td>{mov ? MOVIMENTO[mov] : <span className="muted">Nada a enviar</span>}</td>
                              <td className="r num">{brl(b.valor)}</td>
                            </tr>
                          );
                        })}
                      </tbody>
                    </table>
                  </TabelaResponsiva>
                  <div className="bol-tot">
                    <span>
                      {r.marcados.length} {plural(r.marcados.length, "boleto marcado", "boletos marcados")}
                    </span>
                    <b data-testid="remessa-total">{brl(r.total)}</b>
                  </div>
                </>
              </CorpoDaLista>
              <div className="acts" style={{ display: "flex", gap: 8, justifyContent: "flex-end", marginTop: 8 }}>
                <button className="btn ghost" onClick={() => r.setPasso(1)}>
                  Voltar
                </button>
                <button className="btn primary" disabled={r.sel.length === 0 || r.ocupado} onClick={() => void r.gerar()} data-testid="remessa-gerar">
                  <FileText className="ic" />
                  Gerar arquivo
                </button>
              </div>
            </section>
          )}

          {r.passo === 3 && r.gerada && (
            <section className="fsec reveal">
              <header>
                <h2>Arquivo gerado</h2>
                <p>Importe o arquivo no internet banking para registrar os boletos.</p>
              </header>
              <AvisoHomologacao texto={r.gerada.aviso} />
              <div className="bol-arq">
                <CheckCircle className="ic" weight="fill" />
                <div>
                  <b data-testid="remessa-arquivo">{r.gerada.arquivo_nome}</b>
                  <small>
                    {r.gerada.banco_nome} · {r.gerada.formato.replace("cnab", "CNAB ")} · {r.gerada.quantidade} {plural(r.gerada.quantidade, "boleto", "boletos")} · {brl(r.gerada.valor_total)} · remessa nº {r.gerada.numero}
                  </small>
                </div>
                <button className="btn primary" onClick={() => void r.baixarRemessa(r.gerada!.id)} disabled={r.baixando} data-testid="remessa-baixar">
                  <DownloadSimple className="ic" />
                  Baixar arquivo
                </button>
              </div>
              <div className="table-wrap" style={{ marginTop: 12 }}>
                <table aria-label="Arquivo gerado">
                  <thead>
                    <tr>
                      <th>Boleto</th>
                      <th>Cliente</th>
                      <th>Enviado como</th>
                      <th className="r">Valor</th>
                    </tr>
                  </thead>
                  <tbody>
                    {r.gerada.itens.map((i) => (
                      <tr key={i.boleto_id}>
                        <td className="mono">{i.nosso_numero}</td>
                        <td>{i.cliente}</td>
                        <td>{MOVIMENTO[i.movimento]}</td>
                        <td className="r num">{brl(i.valor)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              <p className="muted" style={{ fontSize: 12.5 }}>
                Os boletos novos ficam <b>Enviado</b> ao gerar o arquivo; o banco confirma (ou rejeita) no arquivo de retorno.
              </p>
              <div className="acts" style={{ display: "flex", gap: 8, justifyContent: "flex-end" }}>
                <Link to="/financeiro/boletos" className="btn ghost">
                  Ver boletos
                </Link>
                <button className="btn" onClick={r.novaRemessa}>
                  Nova remessa
                </button>
              </div>
            </section>
          )}
        </div>
        <ComoFunciona
          titulo="Veja como funciona"
          texto="Remessa é o arquivo com os dados dos boletos para registro no banco."
          passos={[
            ["Filtre os boletos", "Selecione a forma de pagamento e o período de vencimento."],
            ["Marque e gere o arquivo", "Confira a lista e gere a remessa com os boletos marcados."],
            ["Envie ao banco", "Importe o arquivo no internet banking para registrar os boletos."],
          ]}
          nota={
            <>
              <b>Boleto registrado</b>, arquivos <b>CNAB 240 e CNAB 400</b>. <BancosCompativeis />
            </>
          }
        />
      </div>
    </>
  );
}

function Historico({
  historico,
  onBaixar,
  baixando,
}: {
  historico: ReturnType<typeof useBoletoRemessa>["historico"];
  onBaixar: (id: string) => Promise<unknown>;
  baixando: boolean;
}) {
  const erro = estadoDaLista(historico, false) === "erro";
  if (!erro && (!historico.data || historico.data.items.length === 0)) return null;
  return (
    <section className="fsec reveal">
      <header>
        <h2>Remessas geradas</h2>
        <p>O arquivo permanece armazenado e pode ser baixado novamente.</p>
      </header>
      {erro || !historico.data ? (
        <ErroCarregar q={historico} oque="as remessas geradas" />
      ) : (
        <TabelaResponsiva
          rotulo="Remessas geradas"
          className="table-wrap"
          colunas={[
            { id: "numero", label: "Nº", prioridade: 1 },
            { id: "arquivo", label: "Arquivo", prioridade: 1 },
            { id: "forma", label: "Forma de pagamento", prioridade: 2 },
            { id: "gerada", label: "Gerada em", prioridade: 1 },
            { id: "boletos", label: "Boletos", prioridade: 2 },
            { id: "valor", label: "Valor", prioridade: 1 },
            { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" },
          ]}
        >
          <table>
            <thead>
              <tr>
                <th>Nº</th>
                <th>Arquivo</th>
                <th>Forma de pagamento</th>
                <th>Gerada em</th>
                <th className="r">Boletos</th>
                <th className="r">Valor</th>
                <ThAcoes />
              </tr>
            </thead>
            <tbody>
              {historico.data.items.map((r) => (
                <tr key={r.id} data-testid="linha-remessa-gerada">
                  <td className="mono">{r.numero}</td>
                  <td className="mono">{r.arquivo_nome}</td>
                  <td>{r.forma_nome}</td>
                  <td className="num">
                    {dataHoraBR(r.criado_em)} <small className="muted">{r.ator_nome}</small>
                  </td>
                  <td className="r num">{r.quantidade}</td>
                  <td className="r num">{brl(r.valor_total)}</td>
                  <td>
                    <button className="icon-btn" aria-label={`Baixar remessa ${r.numero}`} onClick={() => void onBaixar(r.id)} disabled={baixando}>
                      <DownloadSimple className="ic" />
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </TabelaResponsiva>
      )}
    </section>
  );
}
