import { msgErroSimples } from "../../lib/erro";
import { ArrowLeft, CheckCircle, DownloadSimple, FileText, MagnifyingGlass } from "@phosphor-icons/react";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { ErroApoio, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { brl, dataHoraBR, plural } from "../../lib/format";
import { api } from "../../lib/session";
import { Empty, Field, Input, Select, useToast, ThAcoes } from "../../ui/ui";
import { useBaixarArquivo } from "../../ui/useBaixarArquivo";
import { AvisoHomologacao, BancosCompativeis, ComoFunciona, MOVIMENTO, SeloBoleto, useFormasBoleto, type Boleto } from "./boletoComum";
import { contasDoPlano, dataBRd, EntidadeEscolhida, FinTabs, periodoDoMes, OQUE, useFinPlano } from "./comum";
import { parseNum } from "../../lib/numeros";
import { SelectBusca } from "../../ui/SelectBusca";

type Filtro = { forma: string; situacao: string; de: string; ate: string; compDe: string; compAte: string; plano: string; valorDe: string; valorAte: string; clienteId: string; clienteNome: string };

const SITUACOES = [
  { value: "pendente_remessa", label: "Para enviar (novos e instruções)" },
  { value: "", label: "Todas" },
  { value: "nao_enviado", label: "Não enviado" },
  { value: "enviado", label: "Enviado" },
  { value: "cancelado", label: "Cancelado" },
  { value: "protestado", label: "Protestado" },
  { value: "rejeitado", label: "Rejeitado" },
];

/** O que o boleto leva na remessa: novo vai como registro; cancelado ou com protesto pedido vai como instrução. */
function movimentoDe(b: Boleto): "entrada" | "baixa" | "protesto" | null {
  if (b.instrucao === "baixa") return "baixa";
  if (b.instrucao === "protesto") return "protesto";
  return b.situacao === "nao_enviado" ? "entrada" : null;
}

export function BoletoRemessa() {
  const toast = useToast();
  const { baixar, baixando } = useBaixarArquivo();
  const qc = useQueryClient();
  const formas = useFormasBoleto();
  const plano = useFinPlano();
  const mes = periodoDoMes();
  const [passo, setPasso] = useState<1 | 2 | 3>(1);
  const [form, setForm] = useState<Filtro>({ forma: "", situacao: "pendente_remessa", de: mes.de, ate: mes.ate, compDe: "", compAte: "", plano: "", valorDe: "", valorAte: "", clienteId: "", clienteNome: "" });
  const [filtro, setFiltro] = useState<Filtro | null>(null);
  const [sel, setSel] = useState<string[]>([]);
  const [ocupado, setOcupado] = useState(false);
  const [erro, setErro] = useState("");
  const [gerada, setGerada] = useState<Awaited<ReturnType<typeof gerarRemessa>> | null>(null);

  const lista = useQuery({
    queryKey: ["boletos", "remessa", filtro],
    enabled: !!filtro,
    queryFn: () =>
      api.call(
        api.client.GET("/financeiro/boletos", {
          params: {
            query: {
              forma_pagamento_id: filtro!.forma,
              situacao: (filtro!.situacao || undefined) as never,
              de: filtro!.de || undefined,
              ate: filtro!.ate || undefined,
              competencia_de: filtro!.compDe || undefined,
              competencia_ate: filtro!.compAte || undefined,
              plano_conta_id: filtro!.plano || undefined,
              valor_de: filtro!.valorDe ? String(parseNum(filtro!.valorDe)) : undefined,
              valor_ate: filtro!.valorAte ? String(parseNum(filtro!.valorAte)) : undefined,
              pessoa_id: filtro!.clienteId || undefined,
              per_page: 500,
              sort: "vencimento",
            },
          },
        }),
      ),
  });
  const itens = lista.data?.items ?? [];
  const elegiveis = itens.filter((b) => movimentoDe(b));
  const marcados = itens.filter((b) => sel.includes(b.id));
  const total = marcados.reduce((s, b) => s + (movimentoDe(b) === "entrada" ? parseNum(b.valor) : 0), 0);

  const buscar = () => {
    if (!form.forma) return setErro("Selecione a forma de pagamento dos boletos.");
    if (!form.de || !form.ate) return setErro("Informe o período de vencimento.");
    setErro("");
    setFiltro(form);
    setSel([]);
    setPasso(2);
  };
  const gerar = async () => {
    if (!filtro) return;
    setOcupado(true);
    try {
      const r = await gerarRemessa(filtro.forma, sel);
      setGerada(r);
      setPasso(3);
      qc.invalidateQueries({ queryKey: ["boletos"] });
      toast(`Remessa nº ${r.numero} gerada com ${r.quantidade} ${plural(r.quantidade, "boleto", "boletos")}`);
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    } finally {
      setOcupado(false);
    }
  };
  const baixarRemessa = (id: string) => baixar(`/financeiro/boletos/remessas/${id}/arquivo`, { falha: "Não foi possível concluir." });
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
          <li key={p} className={i + 1 < passo ? "feito" : i + 1 === passo ? "atual" : ""}>
            <span>{i + 1 < passo ? <CheckCircle className="ic" weight="fill" /> : i + 1}</span>
            {p}
          </li>
        ))}
      </ol>

      <div className="bol-pagina">
        <div>
          {passo === 1 && (
            <>
              <section className="fsec reveal">
                <header>
                  <h2>Selecione os boletos da remessa</h2>
                  <p>Filtre pela situação, pela forma de pagamento e pelo período. Na próxima etapa, marque os que serão incluídos no arquivo.</p>
                </header>
                {/* `useFormasBoleto` devolve `data ?? []` do cache comum: o erro só toma o lugar quando nunca carregou (refetch que falha mantém o formulário) */}
                {formas.isError && formas.dataUpdatedAt === 0 ? <ErroCarregar q={formas} oque="as formas de pagamento" /> : formas.data.length === 0 && !formas.isLoading && <Empty title="Nenhuma forma de pagamento emite boletos" text="Em Financeiro › Contas, plano e categorias › Formas de pagamento, ative “Emitir boletos” numa forma de modalidade Boleto e configure o banco." />}
                <ErroApoio consultas={[[plano, OQUE.plano]]} />
                <div className="fgrid g4">
                  <Field label="Situação do boleto" req>
                    <Select value={form.situacao} onChange={(e) => setForm({ ...form, situacao: e.target.value })} options={SITUACOES.filter((s) => s.value !== "")} placeholder="Todas" data-testid="remessa-situacao" />
                  </Field>
                  <Field label="Forma de pagamento" req error={erro && !form.forma ? erro : undefined} hint="Só traz as formas configuradas como boleto">
                    <Select value={form.forma} onChange={(e) => setForm({ ...form, forma: e.target.value })} placeholder="Selecione" options={formas.data.map((f) => ({ value: f.id, label: f.nome }))} data-testid="remessa-forma" />
                  </Field>
                  <Field label="Vencimento de" req>
                    <Input type="date" value={form.de} onChange={(e) => setForm({ ...form, de: e.target.value })} data-testid="remessa-de" />
                  </Field>
                  <Field label="Vencimento até" req>
                    <Input type="date" value={form.ate} onChange={(e) => setForm({ ...form, ate: e.target.value })} data-testid="remessa-ate" />
                  </Field>
                  <Field label="Competência de">
                    <Input type="date" value={form.compDe} onChange={(e) => setForm({ ...form, compDe: e.target.value })} />
                  </Field>
                  <Field label="Competência até">
                    <Input type="date" value={form.compAte} onChange={(e) => setForm({ ...form, compAte: e.target.value })} />
                  </Field>
                  <Field label="Plano de contas">
                    <SelectBusca value={form.plano} onChange={(e) => setForm({ ...form, plano: e.target.value })} placeholder="Todos" options={contasDoPlano(plano.data, "receber").map((p) => ({ value: p.id, label: `${p.codigo} ${p.nome}` }))} />
                  </Field>
                  <Field como="grupo" label="Cliente">
                    <EntidadeEscolhida
                      tipo="cliente"
                      escolhida={form.clienteId ? { nome: form.clienteNome } : null}
                      onPick={(p) => setForm({ ...form, clienteId: p.id, clienteNome: p.nome })}
                      onLimpar={() => setForm({ ...form, clienteId: "", clienteNome: "" })}
                      rotulo="Limpar cliente"
                    />
                  </Field>
                  <Field label="Valor de">
                    <Input inputMode="decimal" value={form.valorDe} onChange={(e) => setForm({ ...form, valorDe: e.target.value })} />
                  </Field>
                  <Field label="Valor até">
                    <Input inputMode="decimal" value={form.valorAte} onChange={(e) => setForm({ ...form, valorAte: e.target.value })} />
                  </Field>
                </div>
                <div className="acts" style={{ display: "flex", gap: 8, justifyContent: "flex-end", marginTop: 12 }}>
                  <button className="btn ghost" onClick={() => setForm({ ...form, forma: "", situacao: "pendente_remessa", compDe: "", compAte: "", plano: "", valorDe: "", valorAte: "", clienteId: "", clienteNome: "" })}>
                    Limpar
                  </button>
                  <button className="btn primary" onClick={buscar} data-testid="remessa-buscar">
                    <MagnifyingGlass className="ic" />
                    Buscar
                  </button>
                </div>
              </section>
              <Historico onBaixar={baixarRemessa} baixando={baixando} />
            </>
          )}

          {passo === 2 && (
            <section className="fsec reveal">
              <header>
                <h2>Marque e gere o arquivo</h2>
                <p>
                  {lista.isLoading ? "Buscando…" : estadoDaLista(lista, false) === "erro" ? "A busca dos boletos falhou." : `${resumoBusca(itens.length, elegiveis.length)} Marque os boletos a incluir no arquivo.`}
                </p>
              </header>
              <CorpoDaLista
                q={lista}
                oque="os boletos"
                vazio={itens.length === 0 ? <Empty title="Nenhum boleto com esses filtros" text="Volte e altere a situação, a forma de pagamento ou o período de vencimento." /> : null}
              >
                <>
                  <TabelaResponsiva rotulo="Selecione os boletos da remessa" className="table-wrap" colunas={[{ id: "selecao", label: "Seleção", prioridade: 1, papel: "selecao" }, { id: "boleto", label: "Boleto", prioridade: 1 }, { id: "cliente", label: "Cliente", prioridade: 1 }, { id: "vencimento", label: "Vencimento", prioridade: 1 }, { id: "situacao", label: "Situação", prioridade: 1 }, { id: "vai", label: "Enviado como", prioridade: 1 }, { id: "valor", label: "Valor", prioridade: 1 }]}>
                    <table>
                      <thead>
                        <tr>
                          <th style={{ width: 36 }}>
                            <input type="checkbox" aria-label="Marcar todos" checked={elegiveis.length > 0 && sel.length === elegiveis.length} onChange={(e) => setSel(e.target.checked ? elegiveis.map((b) => b.id) : [])} data-testid="remessa-marcar-todos" />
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
                        {itens.map((b) => {
                          const mov = movimentoDe(b);
                          return (
                            <tr key={b.id} data-testid="linha-remessa">
                              <td>
                                <input type="checkbox" disabled={!mov} aria-label={`Marcar boleto ${b.nosso_numero}`} checked={sel.includes(b.id)} onChange={(e) => setSel(e.target.checked ? [...sel, b.id] : sel.filter((x) => x !== b.id))} />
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
                    <span>{marcados.length} {plural(marcados.length, "boleto marcado", "boletos marcados")}</span>
                    <b data-testid="remessa-total">{brl(total)}</b>
                  </div>
                </>
              </CorpoDaLista>
              <div className="acts" style={{ display: "flex", gap: 8, justifyContent: "flex-end", marginTop: 8 }}>
                <button className="btn ghost" onClick={() => setPasso(1)}>
                  Voltar
                </button>
                <button className="btn primary" disabled={sel.length === 0 || ocupado} onClick={gerar} data-testid="remessa-gerar">
                  <FileText className="ic" />
                  Gerar arquivo
                </button>
              </div>
            </section>
          )}

          {passo === 3 && gerada && (
            <section className="fsec reveal">
              <header>
                <h2>Arquivo gerado</h2>
                <p>Importe o arquivo no internet banking para registrar os boletos.</p>
              </header>
              <AvisoHomologacao texto={gerada.aviso} />
              <div className="bol-arq">
                <CheckCircle className="ic" weight="fill" />
                <div>
                  <b data-testid="remessa-arquivo">{gerada.arquivo_nome}</b>
                  <small>
                    {gerada.banco_nome} · {gerada.formato.replace("cnab", "CNAB ")} · {gerada.quantidade} {plural(gerada.quantidade, "boleto", "boletos")} · {brl(gerada.valor_total)} · remessa nº {gerada.numero}
                  </small>
                </div>
                <button className="btn primary" onClick={() => baixarRemessa(gerada.id)} disabled={baixando} data-testid="remessa-baixar">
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
                    {gerada.itens.map((i) => (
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
                <button className="btn" onClick={() => (setPasso(1), setGerada(null), setSel([]), setFiltro(null))}>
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

async function gerarRemessa(forma: string, ids: string[]) {
  return api.call(api.client.POST("/financeiro/boletos/remessas", { body: { forma_pagamento_id: forma, boleto_ids: ids } }));
}

function Historico({ onBaixar, baixando }: { onBaixar: (id: string) => Promise<unknown>; baixando: boolean }) {
  const lista = useQuery({ queryKey: ["boletos", "remessas"], queryFn: () => api.call(api.client.GET("/financeiro/boletos/remessas", { params: { query: { per_page: 10 } } })) });
  const erro = estadoDaLista(lista, false) === "erro";
  if (!erro && (!lista.data || lista.data.items.length === 0)) return null;
  return (
    <section className="fsec reveal">
      <header>
        <h2>Remessas geradas</h2>
        <p>O arquivo permanece armazenado e pode ser baixado novamente.</p>
      </header>
      {erro || !lista.data ? (
        <ErroCarregar q={lista} oque="as remessas geradas" />
      ) : (
      <TabelaResponsiva rotulo="Remessas geradas" className="table-wrap" colunas={[{ id: "numero", label: "Nº", prioridade: 1 }, { id: "arquivo", label: "Arquivo", prioridade: 1 }, { id: "forma", label: "Forma de pagamento", prioridade: 2 }, { id: "gerada", label: "Gerada em", prioridade: 1 }, { id: "boletos", label: "Boletos", prioridade: 2 }, { id: "valor", label: "Valor", prioridade: 1 }, { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" }]}>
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
            {lista.data.items.map((r) => (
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
                  <button className="icon-btn" aria-label={`Baixar remessa ${r.numero}`} onClick={() => onBaixar(r.id)} disabled={baixando}>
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

/** «3 boletos encontrados, 2 podem entrar na remessa.» / «1 boleto encontrado, 1 pode entrar na remessa.» */
function resumoBusca(total: number, elegiveis: number) {
  return `${total} ${plural(total, "boleto encontrado", "boletos encontrados")}, ${elegiveis} ${plural(elegiveis, "pode entrar", "podem entrar")} na remessa.`;
}
