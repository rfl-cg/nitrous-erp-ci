import { msgErro } from "../../lib/erro";
import { RodapePaginacao } from "../../ui/Paginacao";
import { ehProblema, type Schemas } from "@nitrous/api-client";
import { ArrowUUpLeft, Bank, Checks, DotsThree, Handshake, MagnifyingGlass, Plus, Trash, X } from "@phosphor-icons/react";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useSearch } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import { useRegistrosPorPagina } from "../../lib/gerais";
import { brl, iniciaisAttrs, plural } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { TabelaResponsiva, type ColunaResponsiva } from "../../ui/ListaCartoes";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { Empty, Field, Input, Modal, Popover, Select, Spinner, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { dataBRd, EntidadeEscolhida, errosDe, FinTabs, hoje, naMaquininha, OQUE, useFinContas } from "./comum";
import { useDebouncedValor, usePaginaQueReinicia } from "../../lib/debounce";
import { parseNum } from "../../lib/numeros";
import { RAIZ_CAMADA, useIrParaErro } from "../../lib/ir-para-erro";
import { useCodigoGerente } from "../../ui/CodigoGerenteModal";
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";
import "./boletos.css"; // o resumo por situação usa .bol-resumo

// CHQ-01: cheques recebidos (pré-datados). Lista, carteira por data e as ações de cada cheque. A baixa da parcela e o estorno
// acontecem no servidor, pelo caminho de sempre do Financeiro; aqui só se pede a ação e se mostra o resultado.

type Cheque = Schemas["ChequeRecebido"];

const SITUACAO: Record<string, { rotulo: string; cor: string }> = {
  em_carteira: { rotulo: "Em carteira", cor: "azul" },
  depositado: { rotulo: "Depositado", cor: "amarelo" },
  compensado: { rotulo: "Compensado", cor: "verde" },
  devolvido: { rotulo: "Devolvido", cor: "vermelho" },
  repassado: { rotulo: "Repassado", cor: "roxo" },
};

const ANTECIPADO = "cheque_antes_do_bom_para";
const ehAntecipado = (e: unknown) => ehProblema(e, ANTECIPADO);

function SeloCheque({ c }: { c: Cheque }) {
  const s = SITUACAO[c.status] ?? { rotulo: c.status, cor: "cinza" };
  return (
    <span className="cell-name">
      <span className={`status sit-${s.cor}`}>{s.rotulo}</span>
      {c.status === "devolvido" && c.devolvido_motivo && <small>{c.devolucoes > 1 ? `${c.devolucoes} devoluções · ` : ""}{c.devolvido_motivo}</small>}
      {c.status === "em_carteira" && c.dias_para_bom_para < 0 && <small>bom para vencido há {-c.dias_para_bom_para} {plural(-c.dias_para_bom_para, "dia", "dias")}</small>}
    </span>
  );
}

export function ChequesLista() {
  const registrosPorPagina = useRegistrosPorPagina();
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const busca0 = useSearch({ strict: false }) as { de?: string; ate?: string; cheque?: string };
  const [visao, setVisao] = useState<"lista" | "carteira">("lista");
  const [q, setQ] = useState("");
  const busca = useDebouncedValor(q, 250);
  const [situacao, setSituacao] = useState("");
  const [de, setDe] = useState(busca0.de ?? "");
  const [ate, setAte] = useState(busca0.ate ?? "");
  const [page, setPage] = usePaginaQueReinicia(busca); // volta à 1 junto com a busca atrasada, sem consulta com a página velha
  const [novo, setNovo] = useState(false);
  const [depositar, setDepositar] = useState<Cheque | null>(null);
  const [devolver, setDevolver] = useState<Cheque | null>(null);
  const [repassar, setRepassar] = useState<Cheque | null>(null);

  // o link da Agenda e do sino abre a lista já filtrada no cheque
  useEffect(() => {
    if (busca0.cheque) setSituacao("");
  }, [busca0.cheque]);

  const lista = useQuery({
    queryKey: ["cheques", "lista", busca, situacao, de, ate, page, registrosPorPagina],
    queryFn: () =>
      api.call(
        api.client.GET("/financeiro/cheques", {
          params: { query: { q: busca || undefined, status: (situacao || undefined) as never, de: de || undefined, ate: ate || undefined, page, per_page: registrosPorPagina } },
        }),
      ),
    placeholderData: keepPreviousData,
    enabled: visao === "lista",
  });
  const carteira = useQuery({
    queryKey: ["cheques", "carteira"],
    queryFn: () => api.call(api.client.GET("/financeiro/cheques/carteira", { params: { query: {} } })),
    enabled: visao === "carteira",
  });
  const itens = lista.data?.items ?? [];
  const recarregar = () => {
    qc.invalidateQueries({ queryKey: ["cheques"] });
    qc.invalidateQueries({ queryKey: ["receber"] }); // chave-dinamica: [tipo, "lista", …] em financeiro/Lancamentos.tsx
    qc.invalidateQueries({ queryKey: ["pagar"] }); // chave-dinamica: [tipo, "lista", …] em financeiro/Lancamentos.tsx
  };
  const filtrando = !!(busca || de || ate);
  const limpar = () => (setQ(""), setSituacao(""), setDe(""), setAte(""), setPage(1));

  const compensar = async (c: Cheque) => {
    if (!(await confirm(`Compensar o cheque nº ${c.numero}?`, `A parcela nº ${c.lancamento_numero} recebe a baixa de ${brl(c.valor)} na conta ${c.conta_financeira_nome || "do depósito"}.`, "Compensar"))) return;
    try {
      const feito = await naMaquininha(confirm, (confirmar) =>
        api.call(api.client.POST("/financeiro/cheques/{id}/compensar", { params: { path: { id: c.id } }, body: { confirmar_cobranca_na_maquininha: confirmar || undefined } })),
      );
      if (feito === null) return;
      toast("Cheque compensado: a parcela foi baixada");
      recarregar();
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  };
  const reapresentar = async (c: Cheque) => {
    if (!(await confirm(`Reapresentar o cheque nº ${c.numero}?`, "Ele volta para a carteira e pode ser depositado de novo. A devolução fica no histórico. Só vale depois da primeira devolução.", "Reapresentar"))) return;
    try {
      await api.call(api.client.POST("/financeiro/cheques/{id}/reapresentar", { params: { path: { id: c.id } } }));
      toast("Cheque de volta à carteira");
      recarregar();
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  };
  const excluir = async (c: Cheque) => {
    if (!(await confirm(`Excluir o cheque nº ${c.numero}?`, "Ele ainda está na carteira e não mexeu em nenhuma parcela.", "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE("/financeiro/cheques/{id}", { params: { path: { id: c.id } } }));
      toast("Cheque excluído");
      recarregar();
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  };

  const resumo = lista.data?.resumo ?? [];
  const vazioTotal = !lista.isLoading && itens.length === 0 && !filtrando && !situacao;

  return (
    <>
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">Financeiro</div>
          <h1>Cheques recebidos</h1>
        </div>
        <div className="actions">
          {can("financeiro.cheques.criar") && (
            <button className="btn primary" onClick={() => setNovo(true)} data-testid="novo-cheque">
              <Plus className="ic" />
              Novo cheque
            </button>
          )}
        </div>
      </div>
      <FinTabs />

      <div className="toolbar reveal">
        <button className={`chip ${visao === "lista" ? "on" : ""}`} onClick={() => setVisao("lista")} aria-pressed={visao === "lista"} data-testid="visao-lista">
          Lista
        </button>
        <button className={`chip ${visao === "carteira" ? "on" : ""}`} onClick={() => setVisao("carteira")} aria-pressed={visao === "carteira"} data-testid="visao-carteira">
          Em carteira por data
        </button>
      </div>

      {visao === "carteira" ? (
        estadoDaLista(carteira, false) === "erro" ? (
          <ErroCarregar q={carteira} oque="a carteira" />
        ) : (
          <>
            <AvisoAtualizar q={carteira} />
            <Carteira dados={carteira.data} carregando={carteira.isLoading} />
          </>
        )
      ) : (
        <>
          {resumo.length > 0 && (
            <div className="bol-resumo reveal" role="group" aria-label="Situação dos cheques">
              {resumo.map((r) => (
                <button key={r.status} aria-pressed={situacao === r.status} onClick={() => (setSituacao(situacao === r.status ? "" : r.status), setPage(1))} data-testid={`resumo-${r.status}`}>
                  <span>{SITUACAO[r.status]?.rotulo ?? r.status}</span>
                  <b>{brl(r.valor)}</b>
                  <small className="muted">{r.quantidade} {plural(r.quantidade, "cheque", "cheques")}</small>
                </button>
              ))}
            </div>
          )}

          <div className="toolbar reveal">
            <CampoBusca
              valor={q} aoMudar={setQ} rotulo="Buscar cheque" data-testid="busca-cheque" placeholder="Número, emitente ou cliente"
              sugestoes={{
                buscar: async (t, signal) => (await api.call(api.client.GET("/financeiro/cheques", { params: { query: { q: t, status: (situacao || undefined) as never, de: de || undefined, ate: ate || undefined, page: 1, per_page: MAX_SUGESTOES } }, signal }))).items ?? [],
                linha: (c) => ({ titulo: `Cheque nº ${c.numero} · ${c.cliente_nome}`, detalhe: [c.emitente, `bom para ${dataBRd(c.bom_para)}`].filter(Boolean).join(" · "), colunas: [{ titulo: "Valor", valor: brl(c.valor) }] }),
                // o cheque não tem tela própria: escolher deixa só ele na lista, com as ações da linha
                abrir: (c) => setQ(String(c.numero)),
              }}
            />
            <label className="filter-input">
              <span className="muted">Bom para de</span>
              <input type="date" value={de} onChange={(e) => (setDe(e.target.value), setPage(1))} aria-label="Bom para a partir de" />
            </label>
            <label className="filter-input">
              <span className="muted">até</span>
              <input type="date" value={ate} onChange={(e) => (setAte(e.target.value), setPage(1))} aria-label="Bom para até" />
            </label>
            {(filtrando || situacao) && (
              <button className="chip" onClick={limpar}>
                <X className="ic" />
                Limpar filtros
              </button>
            )}
          </div>

          <AvisoAtualizar q={lista} />
          <CorpoDaLista
            q={lista}
            oque="os cheques"
            vazio={itens.length === 0 ? (
              vazioTotal ? (
                <div className="reveal" data-testid="cheques-vazio">
                  <Empty
                    icon={<Checks className="ic" />}
                    title="Nenhum cheque recebido"
                    text="Registre o cheque pré-datado do cliente ligado à parcela a receber. Aqui você acompanha o «bom para», deposita, compensa, devolve ou repassa a um fornecedor."
                    action={
                      can("financeiro.cheques.criar") && (
                        <button className="btn primary" onClick={() => setNovo(true)}>
                          <Plus className="ic" />
                          Novo cheque
                        </button>
                      )
                    }
                  />
                </div>
              ) : (
                <Empty icon={<MagnifyingGlass className="ic" />} title="Nada encontrado" text="Mude os filtros para ver outros cheques." />
              )
            ) : null}
          >
            <>
              <TabelaResponsiva rotulo="Cheques recebidos"
                className="table-wrap reveal"
                reiniciar={`${busca}${situacao}${de}${ate}${page}`}
                colunas={[
                  { id: "bom", label: "Bom para", prioridade: 1 },
                  { id: "cheque", label: "Cheque", prioridade: 1 },
                  { id: "cliente", label: "Cliente", prioridade: 1 },
                  { id: "emitente", label: "Emitente", prioridade: 3 },
                  { id: "parcela", label: "Parcela", prioridade: 2 },
                  { id: "situacao", label: "Situação", prioridade: 1 },
                  { id: "valor", label: "Valor", prioridade: 1 },
                  { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" as const },
                ] satisfies ColunaResponsiva[]}
              >
                <table data-testid="tabela-cheques">
                  <thead>
                    <tr>
                      <th>Bom para</th>
                      <th>Cheque</th>
                      <th>Cliente</th>
                      <th>Emitente</th>
                      <th>Parcela</th>
                      <th>Situação</th>
                      <th className="r">Valor</th>
                      <ThAcoes />
                    </tr>
                  </thead>
                  <tbody>
                    {itens.map((c, k) => (
                      <tr key={c.id} style={{ ["--i" as string]: k }} data-testid="linha-cheque" className={busca0.cheque === c.id ? "sel" : undefined}>
                        <td className="num">{dataBRd(c.bom_para)}</td>
                        <td>
                          <div className="cell-name">
                            <b className="mono">nº {c.numero}</b>
                            <small>
                              {c.banco} · ag. {c.agencia || "—"} · c/c {c.conta || "—"}
                            </small>
                          </div>
                        </td>
                        <td>
                          <div className="cell-name" {...iniciaisAttrs(c.cliente_nome)}>
                            <b>{c.cliente_nome}</b>
                          </div>
                        </td>
                        <td>{c.emitente}</td>
                        <td>
                          <Link to="/financeiro/contas-a-receber/$id" params={{ id: c.lancamento_id }}>
                            nº {c.lancamento_numero}
                          </Link>
                          <small className="muted"> ({c.lancamento_parcela})</small>
                        </td>
                        <td>
                          <SeloCheque c={c} />
                        </td>
                        <td className="r num">{brl(c.valor)}</td>
                        <td>
                          <div className="row-act">
                            {can("financeiro.cheques.editar") && can("financeiro.baixar") && <Acoes c={c} onDepositar={setDepositar} onCompensar={compensar} onDevolver={setDevolver} onRepassar={setRepassar} onReapresentar={reapresentar} />}
                            {c.status === "em_carteira" && can("financeiro.cheques.excluir") && (
                              <button className="icon-btn" aria-label={`Excluir o cheque ${c.numero}`} onClick={() => excluir(c)} data-testid="excluir-cheque">
                                <Trash className="ic" />
                              </button>
                            )}
                          </div>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </TabelaResponsiva>
              <RodapePaginacao pagina={page} total={lista.data?.total ?? 0} tamanho={registrosPorPagina} paginar={setPage} nome="cheques" extra={<b className="num">{brl(lista.data?.soma)}</b>} botaoClasse="btn ghost" numero esconder="botoes" />
            </>
          </CorpoDaLista>
        </>
      )}

      {novo && <NovoChequeModal onClose={() => setNovo(false)} onDone={() => (setNovo(false), recarregar())} />}
      {depositar && <DepositarModal cheque={depositar} onClose={() => setDepositar(null)} onDone={() => (setDepositar(null), recarregar())} />}
      {devolver && <DevolverModal cheque={devolver} onClose={() => setDevolver(null)} onDone={() => (setDevolver(null), recarregar())} />}
      {repassar && <RepassarModal cheque={repassar} onClose={() => setRepassar(null)} onDone={() => (setRepassar(null), recarregar())} />}
      {node}
    </>
  );
}

function Acoes({ c, onDepositar, onCompensar, onDevolver, onRepassar, onReapresentar }: { c: Cheque; onDepositar: (c: Cheque) => void; onCompensar: (c: Cheque) => void; onDevolver: (c: Cheque) => void; onRepassar: (c: Cheque) => void; onReapresentar: (c: Cheque) => void }) {
  const pode = (c.status === "devolvido" && c.devolucoes <= 1) || c.status === "em_carteira" || c.status === "depositado" || c.status === "compensado" || c.status === "repassado";
  if (!pode) return null;
  return (
    <Popover
      align="right"
      trigger={({ toggle, ref, open }) => (
        <button ref={ref} className="icon-btn" onClick={toggle} aria-expanded={open} aria-label={`Ações do cheque ${c.numero}`} data-testid="acoes-cheque">
          <DotsThree className="ic" />
        </button>
      )}
    >
      {(close) => (
        <div className="cheque-acoes">
          {c.status === "em_carteira" && (
            <>
              <button className="it" onClick={() => (close(), onDepositar(c))} data-testid="cheque-depositar">
                <Bank className="ic" />
                Depositar
              </button>
              <button className="it" onClick={() => (close(), onRepassar(c))} data-testid="cheque-repassar">
                <Handshake className="ic" />
                Repassar a fornecedor
              </button>
            </>
          )}
          {c.status === "devolvido" && c.devolucoes <= 1 && (
            <button className="it" onClick={() => (close(), onReapresentar(c))} data-testid="cheque-reapresentar">
              <ArrowUUpLeft className="ic" />
              Reapresentar
            </button>
          )}
          {c.status === "depositado" && (
            <button className="it" onClick={() => (close(), onCompensar(c))} data-testid="cheque-compensar">
              <Checks className="ic" />
              Compensar
            </button>
          )}
          {(c.status === "depositado" || c.status === "compensado" || c.status === "repassado") && (
            <button className="it" onClick={() => (close(), onDevolver(c))} data-testid="cheque-devolver">
              <ArrowUUpLeft className="ic" />
              Devolver
            </button>
          )}
        </div>
      )}
    </Popover>
  );
}

function Carteira({ dados, carregando }: { dados?: Schemas["ChequeCarteira"]; carregando: boolean }) {
  if (carregando) return <Spinner />;
  if (!dados || dados.dias.length === 0) return <Empty icon={<Checks className="ic" />} title="Carteira vazia" text="Nenhum cheque à espera do «bom para»." />;
  return (
    <>
      <div className="table-wrap reveal" data-testid="cheques-carteira">
        <table aria-label="Em carteira por data">
          <thead>
            <tr>
              <th>Bom para</th>
              <th className="r">Cheques</th>
              <th className="r">Valor</th>
            </tr>
          </thead>
          <tbody>
            {dados.dias.map((d) => (
              <tr key={d.bom_para} data-testid="linha-carteira">
                <td className="num">
                  <Link to="/financeiro/cheques" search={{ de: d.bom_para, ate: d.bom_para } as never}>
                    {dataBRd(d.bom_para)}
                  </Link>
                  {d.atrasado && <span className="status sit-vermelho" style={{ marginLeft: 8 }}>vencido</span>}
                </td>
                <td className="r num">{d.quantidade}</td>
                <td className="r num">{brl(d.valor)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <RodapePaginacao total={dados.quantidade} nome="cheques" extra={<b className="num">{brl(dados.valor)}</b>} botoes={false} />
    </>
  );
}

function NovoChequeModal({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
  const toast = useToast();
  const [cliente, setCliente] = useState<{ id: string; nome: string } | null>(null);
  const [parcela, setParcela] = useState("");
  const [f, setF] = useState({ numero: "", banco: "", agencia: "", conta: "", emitente: "", valor: "", bom_para: "" });
  const [erros, setErros] = useState<Record<string, string>>({});
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const [salvando, setSalvando] = useState(false);
  const parcelas = useQuery({
    queryKey: ["cheques", "parcelas", cliente?.id],
    queryFn: () => api.call(api.client.GET("/financeiro/contas-a-receber", { params: { query: { pessoa_id: cliente!.id, loja_id: "todas", per_page: 100 } } })),
    enabled: !!cliente,
  });
  const abertas = (parcelas.data?.items ?? []).filter((l) => l.status !== "cancelado" && Number(l.saldo) > 0);
  const escolhida = abertas.find((l) => l.id === parcela);
  const set = (k: keyof typeof f, v: string) => setF((x) => ({ ...x, [k]: v }));

  const salvar = async () => {
    const e: Record<string, string> = {};
    if (!cliente) e.cliente_id = "Escolha o cliente.";
    if (!parcela) e.lancamento_id = "Escolha a parcela que o cheque paga.";
    if (!f.numero.trim()) e.numero = "Informe o número.";
    if (!f.banco.trim()) e.banco = "Informe o banco.";
    if (!f.emitente.trim()) e.emitente = "Informe o emitente.";
    if (!(parseNum(f.valor) > 0)) e.valor = "Informe o valor.";
    if (!f.bom_para) e.bom_para = "Informe o «bom para».";
    setErros(e);
    if (Object.keys(e).length) return irParaErro();
    setSalvando(true);
    try {
      await api.call(api.client.POST("/financeiro/cheques", { body: { cliente_id: cliente!.id, lancamento_id: parcela, numero: f.numero.trim(), banco: f.banco.trim(), agencia: f.agencia.trim(), conta: f.conta.trim(), emitente: f.emitente.trim(), valor: String(parseNum(f.valor)), bom_para: f.bom_para } }));
      toast("Cheque registrado na carteira");
      onDone();
    } catch (err) {
      setErros(errosDe(err));
      if (errosDe(err)._) toast(msgErro(err), "erro");
      else irParaErro();
    } finally {
      setSalvando(false);
    }
  };

  return (
    <Modal
      open
      wide
      onClose={onClose}
      title="Novo cheque recebido"
      footer={
        <>
          <button className="btn ghost" onClick={onClose}>
            Cancelar
          </button>
          <button className="btn primary" onClick={salvar} disabled={salvando} data-testid="cheque-salvar">
            Registrar
          </button>
        </>
      }
    >
      <div className="fgrid g2">
        <Field como="grupo" label="Cliente" req error={erros.cliente_id} span={2}>
          <EntidadeEscolhida
            tipo="cliente"
            escolhida={cliente}
            onPick={(p) => setCliente({ id: p.id, nome: p.nome })}
            onLimpar={() => (setCliente(null), setParcela(""))}
            rotulo="Trocar cliente"
          />
        </Field>
        <Field label="Parcela a receber" req error={erros.lancamento_id} span={2} hint={escolhida ? `Saldo em aberto: ${brl(escolhida.saldo)}` : undefined}>
          <Select
            value={parcela}
            onChange={(e) => setParcela(e.target.value)}
            placeholder={cliente ? (abertas.length ? "Escolha a parcela" : parcelas.isError ? "Não foi possível carregar as parcelas" : "Nenhuma parcela em aberto") : "Escolha o cliente primeiro"}
            disabled={!cliente}
            data-testid="cheque-parcela"
            options={abertas.map((l) => ({ value: l.id, label: `nº ${l.numero} · ${l.descricao} (${l.parcela}/${l.parcelas}) · vence ${dataBRd(l.vencimento)} · ${brl(l.saldo)}` }))}
          />
        </Field>
        <Field label="Nº do cheque" req error={erros.numero}>
          <Input inputMode="numeric" value={f.numero} onChange={(e) => set("numero", e.target.value)} data-testid="cheque-numero" />
        </Field>
        <Field label="Banco" req error={erros.banco}>
          <Input value={f.banco} onChange={(e) => set("banco", e.target.value)} placeholder="Código ou nome" data-testid="cheque-banco" />
        </Field>
        <Field label="Agência" error={erros.agencia}>
          <Input inputMode="numeric" value={f.agencia} onChange={(e) => set("agencia", e.target.value)} />
        </Field>
        <Field label="Conta" error={erros.conta}>
          <Input value={f.conta} onChange={(e) => set("conta", e.target.value)} />
        </Field>
        <Field label="Emitente" req error={erros.emitente} span={2}>
          <Input value={f.emitente} onChange={(e) => set("emitente", e.target.value)} placeholder="Quem assina o cheque" data-testid="cheque-emitente" />
        </Field>
        <Field label="Valor" req error={erros.valor}>
          <Input inputMode="decimal" value={f.valor} onChange={(e) => set("valor", e.target.value)} data-testid="cheque-valor" />
        </Field>
        <Field label="Bom para" req error={erros.bom_para}>
          <Input type="date" value={f.bom_para} onChange={(e) => set("bom_para", e.target.value)} data-testid="cheque-bom-para" />
        </Field>
      </div>
    </Modal>
  );
}

function DepositarModal({ cheque, onClose, onDone }: { cheque: Cheque; onClose: () => void; onDone: () => void }) {
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const contas = useFinContas();
  const [conta, setConta] = useState("");
  const [data, setData] = useState(hoje());
  const [erro, setErro] = useState("");
  const depositar = async (confirmar: boolean) => {
    if (!conta) return setErro("Escolha a conta do depósito.");
    setErro("");
    try {
      await api.call(api.client.POST("/financeiro/cheques/{id}/depositar", { params: { path: { id: cheque.id } }, body: { conta_bancaria_id: conta, data, confirmar_antecipado: confirmar } }));
      toast("Cheque depositado. A parcela baixa quando ele compensar.");
      onDone();
    } catch (e) {
      if (!confirmar && ehAntecipado(e)) {
        if (await confirm("Depositar antes do «bom para»?", msgErro(e), "Depositar mesmo assim", true)) await depositar(true);
        return;
      }
      setErro(msgErro(e));
    }
  };
  return (
    <>
      <Modal
        open
        onClose={onClose}
        title={`Depositar o cheque nº ${cheque.numero}`}
        footer={
          <>
            <button className="btn ghost" onClick={onClose}>
              Cancelar
            </button>
            <button className="btn primary" onClick={() => depositar(false)} data-testid="cheque-depositar-ok">
              Depositar
            </button>
          </>
        }
      >
        <p className="muted">
          {cheque.cliente_nome} · {brl(cheque.valor)} · bom para {dataBRd(cheque.bom_para)}
        </p>
        <ErroApoio consultas={[[contas, OQUE.contas]]} />
        <div className="fgrid g2">
          <Field label="Conta do depósito" req error={erro} span={2}>
            <Select value={conta} onChange={(e) => setConta(e.target.value)} placeholder="Escolha a conta" options={(contas.data?.items ?? []).map((c) => ({ value: c.id, label: c.nome }))} data-testid="cheque-conta" />
          </Field>
          <Field label="Dia do depósito">
            <Input type="date" value={data} onChange={(e) => setData(e.target.value)} />
          </Field>
        </div>
      </Modal>
      {node}
    </>
  );
}

function DevolverModal({ cheque, onClose, onDone }: { cheque: Cheque; onClose: () => void; onDone: () => void }) {
  const toast = useToast();
  const [motivo, setMotivo] = useState("");
  const [data, setData] = useState(hoje());
  const [erro, setErro] = useState("");
  const salvar = async () => {
    if (!motivo.trim()) return setErro("Informe o motivo da devolução.");
    try {
      await api.call(api.client.POST("/financeiro/cheques/{id}/devolver", { params: { path: { id: cheque.id } }, body: { motivo: motivo.trim(), data } }));
      toast("Cheque devolvido: a parcela reabriu e o cliente ficou com aviso");
      onDone();
    } catch (e) {
      setErro(msgErro(e));
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar); // ROB-84: o duplo clique em «Salvar» não manda dois pedidos
  return (
    <Modal
      open
      onClose={onClose}
      title={`Devolver o cheque nº ${cheque.numero}`}
      footer={
        <>
          <button className="btn ghost" onClick={onClose}>
            Cancelar
          </button>
          <button className="btn danger" onClick={executar} disabled={ocupado} aria-busy={ocupado} data-testid="cheque-devolver-ok">
            Devolver
          </button>
        </>
      }
    >
      <p className="muted">A baixa da parcela é estornada (fica no histórico) e o cliente ganha um aviso que aparece na próxima venda.</p>
      <div className="fgrid g2">
        <Field label="Motivo" req error={erro} span={2}>
          <Input value={motivo} onChange={(e) => setMotivo(e.target.value)} placeholder="Ex.: 11 sem fundos" maxLength={300} data-testid="cheque-motivo" />
        </Field>
        <Field label="Dia da devolução">
          <Input type="date" value={data} onChange={(e) => setData(e.target.value)} />
        </Field>
      </div>
    </Modal>
  );
}

function RepassarModal({ cheque, onClose, onDone }: { cheque: Cheque; onClose: () => void; onDone: () => void }) {
  const toast = useToast();
  const [forn, setForn] = useState<{ id: string; nome: string } | null>(null);
  const [conta, setConta] = useState("");
  const [data, setData] = useState(hoje());
  const [erro, setErro] = useState("");
  const { comGerente, node: gerenteNode } = useCodigoGerente();
  const contas = useQuery({
    queryKey: ["cheques", "pagar", forn?.id],
    queryFn: () => api.call(api.client.GET("/financeiro/contas-a-pagar", { params: { query: { pessoa_id: forn!.id, loja_id: "todas", per_page: 100 } } })),
    enabled: !!forn,
  });
  const abertas = (contas.data?.items ?? []).filter((l) => l.status !== "cancelado" && Number(l.saldo) >= Number(cheque.valor));
  const salvar = async () => {
    if (!conta) return setErro("Escolha a conta a pagar.");
    try {
      const r = await comGerente((codigo_gerente) => api.call(api.client.POST("/financeiro/cheques/{id}/repassar", { params: { path: { id: cheque.id } }, body: { lancamento_id: conta, data, codigo_gerente } })));
      if (!r) return;
      toast("Cheque repassado: a conta a pagar foi baixada");
      onDone();
    } catch (e) {
      setErro(msgErro(e));
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar); // ROB-84: o duplo clique em «Salvar» não manda dois pedidos
  return (
    <Modal
      open
      wide
      onClose={onClose}
      title={`Repassar o cheque nº ${cheque.numero}`}
      footer={
        <>
          <button className="btn ghost" onClick={onClose}>
            Cancelar
          </button>
          <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado} data-testid="cheque-repassar-ok">
            Repassar
          </button>
        </>
      }
    >
      {gerenteNode}
      <p className="muted">O cheque de {brl(cheque.valor)} quita a conta a pagar do fornecedor e a parcela do cliente. Só aparecem contas com saldo para o valor do cheque.</p>
      <div className="fgrid g2">
        <Field como="grupo" label="Fornecedor" req span={2}>
          <EntidadeEscolhida
            tipo="fornecedor"
            escolhida={forn}
            onPick={(p) => setForn({ id: p.id, nome: p.nome })}
            onLimpar={() => (setForn(null), setConta(""))}
            rotulo="Trocar fornecedor"
          />
        </Field>
        <Field label="Conta a pagar" req error={erro} span={2}>
          <Select
            value={conta}
            onChange={(e) => setConta(e.target.value)}
            disabled={!forn}
            placeholder={forn ? (abertas.length ? "Escolha a conta" : contas.isError ? "Não foi possível carregar as contas" : "Nenhuma conta com saldo suficiente") : "Escolha o fornecedor primeiro"}
            options={abertas.map((l) => ({ value: l.id, label: `nº ${l.numero} · ${l.descricao} · vence ${dataBRd(l.vencimento)} · saldo ${brl(l.saldo)}` }))}
            data-testid="cheque-conta-pagar"
          />
        </Field>
        <Field label="Dia do repasse">
          <Input type="date" value={data} onChange={(e) => setData(e.target.value)} />
        </Field>
      </div>
    </Modal>
  );
}
