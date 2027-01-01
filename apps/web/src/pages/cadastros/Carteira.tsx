import { ApiError, type Schemas } from "@nitrous/api-client";
import { ArrowsLeftRight, PencilSimple, Plus, Trash } from "@phosphor-icons/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useRef, useState } from "react";
import { fmtDataHoraCurta } from "../../lib/datas";
import { errosDeCampos, msgErro } from "../../lib/erro";
import { novoId } from "../../lib/id";
import { useFuncionariosOpcoes } from "../../lib/listas-apoio";
import { useReiniciarAoTrocar } from "../../lib/useReiniciarAoTrocar";
import { api, useCan } from "../../lib/session";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { Paginacao } from "../../ui/Paginacao";
import { Brl, Empty, Field, Input, InputInteiro, Modal, Select, Switch, Tabs, ThAcoes, useConfirm, useToast } from "../../ui/ui";
import { UFS } from "./comum";
import { VendasTabs } from "../vendas/comum";
import "./carteira.css";
import { SelectBusca } from "../../ui/SelectBusca";

/** CRM-G02: carteira e territórios. Regiões (cidade, bairro ou faixa de CEP) com o vendedor de cada uma, a fila «sem vendedor», «Transferir carteira» e o histórico. */

type Regiao = Schemas["RegiaoCarteira"];
type Lote = Schemas["LoteCarteira"];
type Aba = "regioes" | "transferir" | "fila" | "historico";
type EdicaoRegiao = Schemas["RegiaoCarteiraEntrada"] & { id?: string };

const TIPO: Record<string, string> = { cidade: "Cidade", bairro: "Bairro", cep: "Faixa de CEP" };
const POR_PAGINA = 20;
const SEM_VENDEDOR = "sem";

const abrangencia = (r: Regiao) =>
  r.tipo === "cep" ? `${cepComHifen(r.cep_inicio)} a ${cepComHifen(r.cep_fim)}` : r.tipo === "bairro" ? `${r.bairro} · ${r.cidade}/${r.uf}` : `${r.cidade}/${r.uf}`;
const cepComHifen = (c?: string) => (c && c.length === 8 ? `${c.slice(0, 5)}-${c.slice(5)}` : (c ?? ""));
const quando = fmtDataHoraCurta;

export function Carteira() {
  const can = useCan();
  const podeTransferir = can("cadastros.carteira.transferir");
  const podeVerClientes = can("cadastros.clientes.ver");
  const abas = [
    { value: "regioes" as Aba, label: "Regiões" },
    ...(podeTransferir ? [{ value: "transferir" as Aba, label: "Transferir carteira" }] : []),
    ...(podeVerClientes ? [{ value: "fila" as Aba, label: "Sem vendedor" }] : []),
    { value: "historico" as Aba, label: "Histórico" },
  ];
  const [aba, setAba] = useState<Aba>("regioes");
  // a fila «sem vendedor» leva à transferência já com «de» preenchido
  const [deInicial, setDeInicial] = useState<string>("");
  const irTransferir = (de: string) => {
    setDeInicial(de);
    setAba("transferir");
  };
  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Vendas</div>
          <h1>Carteira e territórios</h1>
        </div>
      </div>
      <VendasTabs />
      <Tabs className="reveal" items={abas} value={abas.some((a) => a.value === aba) ? aba : "regioes"} onChange={setAba} />
      <div className="carteira" data-testid="carteira">
        {aba === "regioes" && <Regioes />}
        {aba === "transferir" && podeTransferir && <Transferir key={deInicial} deInicial={deInicial} aoConcluir={() => setAba("historico")} />}
        {aba === "fila" && podeVerClientes && <Fila aoTransferir={() => irTransferir(SEM_VENDEDOR)} podeTransferir={podeTransferir} />}
        {aba === "historico" && <Historico />}
      </div>
    </>
  );
}

// ---------- Regiões ----------

const regiaoVazia = (): EdicaoRegiao => ({ nome: "", tipo: "cidade", uf: "", cidade: "", bairro: "", cep_inicio: "", cep_fim: "", vendedor_id: "", ordem: 0, ativa: true });

function Regioes() {
  const qc = useQueryClient();
  const toast = useToast();
  const can = useCan();
  const { confirm, node } = useConfirm();
  const vendedores = useFuncionariosOpcoes();
  const [edit, setEdit] = useState<EdicaoRegiao | null>(null);
  const [erros, setErros] = useState<Record<string, string>>({});
  const lista = useQuery({ queryKey: ["carteira", "regioes"], queryFn: () => api.call(api.client.GET("/carteira/regioes", { params: { query: { per_page: 100 } } })) });
  const itens = lista.data?.items ?? [];

  const salvar = useMutation({
    mutationFn: (e: EdicaoRegiao) => {
      const { id, ...corpo } = e;
      const body = { ...corpo, supervisor_id: corpo.supervisor_id || undefined };
      return id ? api.call(api.client.PUT("/carteira/regioes/{id}", { params: { path: { id } }, body })) : api.call(api.client.POST("/carteira/regioes", { body }));
    },
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["carteira", "regioes"] });
      toast("Região salva");
      setEdit(null);
    },
    onError: (e) => setErros(e instanceof ApiError ? errosDeCampos(e) : { _: msgErro(e, "Não foi possível salvar a região.") }),
  });
  const excluir = async (r: Regiao) => {
    if (!(await confirm(`Excluir a região “${r.nome}”?`, "Os clientes já atribuídos permanecem com o vendedor. A regra deixa de valer apenas para novos clientes.", "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE("/carteira/regioes/{id}", { params: { path: { id: r.id } } }));
      qc.invalidateQueries({ queryKey: ["carteira", "regioes"] });
    } catch (e) {
      toast(msgErro(e, "Não foi possível excluir a região."), "erro");
    }
  };
  const abrir = (r?: Regiao) => {
    setErros({});
    setEdit(r ? { id: r.id, nome: r.nome, tipo: r.tipo, uf: r.uf ?? "", cidade: r.cidade ?? "", bairro: r.bairro ?? "", cep_inicio: cepComHifen(r.cep_inicio), cep_fim: cepComHifen(r.cep_fim), vendedor_id: r.vendedor_id, supervisor_id: r.supervisor_id ?? "", ordem: r.ordem ?? 0, ativa: r.ativa !== false } : regiaoVazia());
  };
  const set = (p: Partial<EdicaoRegiao>) => setEdit((e) => (e ? { ...e, ...p } : e));

  return (
    <div className="fsec">
      <header>
        <h2>Regiões</h2>
        <p>Cada região vincula uma cidade, um bairro ou uma faixa de CEP a um vendedor. O cliente novo, sem vendedor, recebe o da região mais específica que cobre o endereço: bairro, depois faixa de CEP, depois cidade.</p>
        {can("cadastros.carteira.editar") && (
          <button className="btn hbtn primary" onClick={() => abrir()} data-testid="carteira-nova-regiao">
            <Plus className="ic plus" />
            Nova região
          </button>
        )}
      </header>
      <CorpoDaLista q={lista} oque="as regiões" vazio={itens.length === 0 ? <Empty title="Nenhuma região" text="Crie uma região para que os clientes novos sejam atribuídos ao vendedor correto." /> : null}>
        <TabelaResponsiva rotulo="Regiões da carteira" paginada className="table-wrap reveal">
          <table data-testid="carteira-regioes">
            <thead>
              <tr>
                <th>Região</th>
                <th>Abrange</th>
                <th>Vendedor</th>
                <th>Supervisor</th>
                <th>Situação</th>
                <ThAcoes />
              </tr>
            </thead>
            <tbody>
              {itens.map((r) => (
                <tr key={r.id}>
                  <td>
                    <b>{r.nome}</b> <small className="muted">{TIPO[r.tipo]}</small>
                  </td>
                  <td className="muted">{abrangencia(r)}</td>
                  <td>{r.vendedor_nome}</td>
                  <td className="muted">{r.supervisor_nome || "—"}</td>
                  <td>
                    <span className={`status ${r.ativa === false ? "neutral" : "success"}`}>{r.ativa === false ? "Inativa" : "Ativa"}</span>
                  </td>
                  <td className="r">
                    {can("cadastros.carteira.editar") && (
                      <>
                        <button className="icon-btn" aria-label={`Editar ${r.nome}`} onClick={() => abrir(r)}>
                          <PencilSimple className="ic" />
                        </button>
                        <button className="icon-btn rm" aria-label={`Excluir ${r.nome}`} onClick={() => excluir(r)}>
                          <Trash className="ic" />
                        </button>
                      </>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </TabelaResponsiva>
      </CorpoDaLista>
      <Modal
        open={!!edit}
        onClose={() => setEdit(null)}
        title={edit?.id ? "Editar região" : "Nova região"}
        footer={
          <>
            <button className="btn ghost" onClick={() => setEdit(null)}>
              Cancelar
            </button>
            <button className="btn primary" disabled={salvar.isPending} aria-busy={salvar.isPending} onClick={() => edit && salvar.mutate(edit)} data-testid="carteira-salvar-regiao">
              Salvar
            </button>
          </>
        }
      >
        {edit && (
          <form className="fgrid carteira-form" onSubmit={(e) => (e.preventDefault(), salvar.mutate(edit))}>
            <ErroOpcoes q={vendedores} oque="os vendedores" />
            {erros._ && <p className="carteira-aviso" role="alert">{erros._}</p>}
            <Field label="Nome" req error={erros.nome} span={2}>
              <Input autoFocus data-testid="regiao-nome" value={edit.nome} onChange={(e) => set({ nome: e.target.value })} placeholder="Zona Sul" />
            </Field>
            <Field label="Tipo" req error={erros.tipo}>
              <Select value={edit.tipo} onChange={(e) => set({ tipo: e.target.value as EdicaoRegiao["tipo"] })} options={[{ value: "cidade", label: "Cidade" }, { value: "bairro", label: "Bairro" }, { value: "cep", label: "Faixa de CEP" }]} />
            </Field>
            {edit.tipo !== "cep" && (
              <>
                <Field label="UF" req error={erros.uf}>
                  <Select data-testid="regiao-uf" value={edit.uf ?? ""} onChange={(e) => set({ uf: e.target.value })} placeholder="Selecione" options={UFS.map((u) => ({ value: u, label: u }))} />
                </Field>
                <Field label="Cidade" req error={erros.cidade}>
                  <Input data-testid="regiao-cidade" value={edit.cidade ?? ""} onChange={(e) => set({ cidade: e.target.value })} />
                </Field>
              </>
            )}
            {edit.tipo === "bairro" && (
              <Field label="Bairro" req error={erros.bairro}>
                <Input value={edit.bairro ?? ""} onChange={(e) => set({ bairro: e.target.value })} />
              </Field>
            )}
            {edit.tipo === "cep" && (
              <>
                <Field label="CEP inicial" req error={erros.cep_inicio}>
                  <Input kind="cep" value={edit.cep_inicio ?? ""} onChange={(e) => set({ cep_inicio: e.target.value })} />
                </Field>
                <Field label="CEP final" req error={erros.cep_fim}>
                  <Input kind="cep" value={edit.cep_fim ?? ""} onChange={(e) => set({ cep_fim: e.target.value })} />
                </Field>
              </>
            )}
            <Field label="Vendedor da região" req error={erros.vendedor_id}>
              <SelectBusca data-testid="regiao-vendedor" value={edit.vendedor_id} onChange={(e) => set({ vendedor_id: e.target.value })} placeholder="Selecione" options={vendedores.data ?? []} />
            </Field>
            <Field label="Supervisor" error={erros.supervisor_id}>
              <SelectBusca value={edit.supervisor_id ?? ""} onChange={(e) => set({ supervisor_id: e.target.value })} placeholder="Nenhum" options={vendedores.data ?? []} />
            </Field>
            <Field label="Desempate" hint="Menor primeiro, quando duas regiões do mesmo tipo cobrem o mesmo endereço." error={erros.ordem}>
              <InputInteiro value={edit.ordem ?? 0} min={0} max={32000} vazio={0} onChange={(n) => set({ ordem: n ?? 0 })} />
            </Field>
            <Field label="Recebe clientes novos" como="div">
              <Switch checked={edit.ativa !== false} onChange={(v) => set({ ativa: v })} label="Região ativa" />
            </Field>
          </form>
        )}
      </Modal>
      {node}
    </div>
  );
}

// ---------- Transferir carteira ----------

type FormTransf = { de: string; para: string; regiao_id: string; uf: string; cidade: string; bairro: string; oportunidades: boolean; meta: boolean; motivo: string };

function Transferir({ deInicial, aoConcluir }: { deInicial: string; aoConcluir: () => void }) {
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const vendedores = useFuncionariosOpcoes();
  const regioes = useQuery({ queryKey: ["carteira", "regioes"], queryFn: () => api.call(api.client.GET("/carteira/regioes", { params: { query: { per_page: 100 } } })) });
  const [f, setF] = useState<FormTransf>({ de: deInicial, para: "", regiao_id: "", uf: "", cidade: "", bairro: "", oportunidades: true, meta: true, motivo: "" });
  const [erro, setErro] = useState("");
  const chave = useRef(novoId()); // repetir o envio (duplo clique, rede lenta) devolve o mesmo lote
  const set = (p: Partial<FormTransf>) => {
    setF((x) => ({ ...x, ...p }));
    previa.reset();
    setErro("");
  };
  const corpo = {
    de_vendedor_id: f.de && f.de !== SEM_VENDEDOR ? f.de : undefined,
    para_vendedor_id: f.para,
    regiao_id: f.regiao_id || undefined,
    uf: f.uf || undefined,
    cidade: f.cidade || undefined,
    bairro: f.bairro || undefined,
    levar_oportunidades: f.oportunidades,
    levar_meta: f.meta,
  };
  const previa = useMutation({
    mutationFn: () => api.call(api.client.POST("/carteira/transferir/previa", { body: corpo })),
    onError: (e) => setErro(msgErro(e, "Não foi possível calcular a prévia.")),
  });
  const transferir = useMutation({
    mutationFn: () => api.call(api.client.POST("/carteira/transferir", { body: { ...corpo, motivo: f.motivo || undefined, chave: chave.current } })),
    onSuccess: (l) => {
      chave.current = novoId();
      qc.invalidateQueries({ queryKey: ["carteira"] });
      qc.invalidateQueries({ queryKey: ["clientes"] });
      toast(`${l.clientes} ${l.clientes === 1 ? "cliente passou" : "clientes passaram"} para ${l.para_nome}`);
      aoConcluir();
    },
    onError: (e) => setErro(msgErro(e, "Não foi possível transferir a carteira.")),
  });
  const p = previa.data;
  const pronto = !!f.para && (!!f.de || !!f.regiao_id || !!f.cidade || !!f.bairro || !!f.uf);
  const confirmar = async () => {
    if (!p) return;
    const de = f.de === SEM_VENDEDOR || !f.de ? "sem vendedor" : (vendedores.data?.find((v) => v.value === f.de)?.label ?? "o vendedor");
    const para = vendedores.data?.find((v) => v.value === f.para)?.label ?? "o vendedor";
    if (await confirm("Transferir carteira?", `${p.clientes} ${p.clientes === 1 ? "cliente sai" : "clientes saem"} de ${de} e passam para ${para}, com ${p.oportunidades} ${p.oportunidades === 1 ? "oportunidade aberta" : "oportunidades abertas"}${f.meta ? " e parte da meta do mês" : ""}. A comissão das vendas realizadas permanece com o vendedor original.`, "Transferir"))
      transferir.mutate();
  };
  const opcoesDe = [{ value: SEM_VENDEDOR, label: "Sem vendedor (fila)" }, ...(vendedores.data ?? [])];
  return (
    <div className="fsec">
      <header>
        <h2>Transferir carteira</h2>
        <p>Transfere os clientes de um vendedor para outro, com as oportunidades abertas e a parte da meta de valor do mês; a comissão das vendas realizadas permanece com o vendedor original.</p>
      </header>
      <ErroOpcoes q={vendedores} oque="os vendedores" />
      <ErroOpcoes q={regioes} oque="as regiões" />
      <form className="fgrid carteira-form" onSubmit={(e) => (e.preventDefault(), pronto && previa.mutate())} data-testid="carteira-transferir">
        <Field label="De" hint="Vazio com «Sem vendedor»: os clientes ainda sem vendedor.">
          <Select data-testid="transf-de" value={f.de} onChange={(e) => set({ de: e.target.value })} placeholder="Selecione" options={opcoesDe} />
        </Field>
        <Field label="Para" req>
          <SelectBusca data-testid="transf-para" value={f.para} onChange={(e) => set({ para: e.target.value })} placeholder="Selecione" options={vendedores.data ?? []} />
        </Field>
        <Field label="Região">
          <Select data-testid="transf-regiao" value={f.regiao_id} onChange={(e) => set({ regiao_id: e.target.value })} placeholder="Todas" options={(regioes.data?.items ?? []).map((r) => ({ value: r.id, label: r.nome }))} />
        </Field>
        <Field label="UF">
          <Select value={f.uf} onChange={(e) => set({ uf: e.target.value })} placeholder="Todas" options={UFS.map((u) => ({ value: u, label: u }))} />
        </Field>
        <Field label="Cidade">
          <Input value={f.cidade} onChange={(e) => set({ cidade: e.target.value })} />
        </Field>
        <Field label="Bairro">
          <Input value={f.bairro} onChange={(e) => set({ bairro: e.target.value })} />
        </Field>
        <Field label="Levar as oportunidades abertas" como="div">
          <Switch checked={f.oportunidades} onChange={(v) => set({ oportunidades: v })} label="Levar as oportunidades abertas" />
        </Field>
        <Field label="Levar a parte da meta do mês" como="div">
          <Switch checked={f.meta} onChange={(v) => set({ meta: v })} label="Levar a parte da meta do mês" />
        </Field>
        <Field label="Motivo" span={2}>
          <Input data-testid="transf-motivo" value={f.motivo} maxLength={300} onChange={(e) => setF((x) => ({ ...x, motivo: e.target.value }))} placeholder="Férias, desligamento, nova região…" />
        </Field>
        <div className="carteira-acoes">
          <button type="submit" className="btn" disabled={!pronto || previa.isPending} aria-busy={previa.isPending} data-testid="carteira-previa">
            Ver prévia
          </button>
        </div>
      </form>
      {erro && <p className="carteira-aviso" role="alert">{erro}</p>}
      {p && (
        <section className="carteira-previa" aria-live="polite" data-testid="carteira-previa-resultado">
          <dl>
            <div>
              <dt>Clientes</dt>
              <dd data-testid="carteira-previa-clientes">{p.clientes}</dd>
            </div>
            <div>
              <dt>Oportunidades abertas</dt>
              <dd>{f.oportunidades ? p.oportunidades : "—"}</dd>
            </div>
            <div>
              <dt>Meta de valor do mês</dt>
              <dd>{f.meta ? <Brl v={p.meta_valor} /> : "—"}</dd>
            </div>
          </dl>
          {p.amostra.length > 0 && (
            <p className="carteira-amostra">
              {p.amostra.join(", ")}
              {p.clientes > p.amostra.length ? ` e mais ${p.clientes - p.amostra.length}` : ""}
            </p>
          )}
          {p.clientes === 0 ? (
            <p className="muted">Nenhum cliente corresponde a este filtro (ou já é do vendedor de destino).</p>
          ) : (
            <button className="btn primary" onClick={confirmar} disabled={transferir.isPending} aria-busy={transferir.isPending} data-testid="carteira-transferir-confirmar">
              <ArrowsLeftRight className="ic" />
              Transferir carteira
            </button>
          )}
        </section>
      )}
      {node}
    </div>
  );
}

// ---------- Fila «sem vendedor» ----------

function Fila({ aoTransferir, podeTransferir }: { aoTransferir: () => void; podeTransferir: boolean }) {
  const [pagina, setPagina] = useState(1);
  const lista = useQuery({
    queryKey: ["clientes", "sem-vendedor", pagina],
    queryFn: () => api.call(api.client.GET("/clientes", { params: { query: { vendedor_id: "sem", ativo: "true", page: pagina, per_page: POR_PAGINA, sort: "nome" } } })),
  });
  const itens = lista.data?.items ?? [];
  return (
    <div className="fsec">
      <header>
        <h2>Clientes sem vendedor</h2>
        <p>Clientes não abrangidos por nenhuma região. Crie uma região ou transfira a carteira a um vendedor.</p>
        {podeTransferir && itens.length > 0 && (
          <button className="btn hbtn" onClick={aoTransferir} data-testid="carteira-fila-transferir">
            <ArrowsLeftRight className="ic" />
            Transferir estes clientes
          </button>
        )}
      </header>
      <CorpoDaLista q={lista} oque="os clientes sem vendedor" vazio={itens.length === 0 ? <Empty title="Nenhum cliente sem vendedor" text="Todos os clientes ativos têm um vendedor." /> : null}>
        <TabelaResponsiva rotulo="Clientes sem vendedor" paginada total={lista.data?.total} className="table-wrap reveal">
          <table data-testid="carteira-fila">
            <thead>
              <tr>
                <th>Cliente</th>
                <th>Cidade</th>
                <th>Telefone</th>
              </tr>
            </thead>
            <tbody>
              {itens.map((c) => (
                <tr key={c.id}>
                  <td>
                    <Link to="/cadastros/clientes/$id" params={{ id: c.id }}>
                      {c.nome}
                    </Link>
                  </td>
                  <td className="muted">{c.cidade ? `${c.cidade}/${c.uf}` : "—"}</td>
                  <td className="muted">{c.celular || c.telefone || "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </TabelaResponsiva>
        <Paginacao pagina={pagina} total={lista.data?.total ?? 0} tamanho={POR_PAGINA} paginar={setPagina} />
      </CorpoDaLista>
    </div>
  );
}

// ---------- Histórico ----------

function Historico() {
  const [pagina, setPagina] = useState(1);
  const [aberto, setAberto] = useState<Lote | null>(null);
  const lista = useQuery({ queryKey: ["carteira", "lotes", pagina], queryFn: () => api.call(api.client.GET("/carteira/lotes", { params: { query: { page: pagina, per_page: POR_PAGINA } } })) });
  const itens = lista.data?.items ?? [];
  return (
    <div className="fsec">
      <header>
        <h2>Histórico de transferências</h2>
        <p>Cada transferência é registrada com o responsável e o que foi transferido. Não é possível excluir nem editar.</p>
      </header>
      <CorpoDaLista q={lista} oque="o histórico" vazio={itens.length === 0 ? <Empty title="Nenhuma transferência ainda" /> : null}>
        <TabelaResponsiva rotulo="Transferências de carteira" paginada total={lista.data?.total} className="table-wrap reveal">
          <table data-testid="carteira-historico">
            <thead>
              <tr>
                <th>Data</th>
                <th>De → Para</th>
                <th className="r">Clientes</th>
                <th className="r">Oportunidades</th>
                <th className="r">Meta</th>
                <th>Por</th>
                <th>Motivo</th>
              </tr>
            </thead>
            <tbody>
              {itens.map((l) => (
                <tr key={l.id}>
                  <td>
                    <button className="link" onClick={() => setAberto(l)} aria-label={`Ver os clientes da transferência de ${quando(l.criada_em)}`}>
                      {quando(l.criada_em)}
                    </button>
                  </td>
                  <td>
                    {l.de_nome || <span className="muted">Sem vendedor</span>} → {l.para_nome}
                  </td>
                  <td className="r">{l.clientes}</td>
                  <td className="r">{l.oportunidades}</td>
                  <td className="r">
                    <Brl v={l.meta_valor} />
                  </td>
                  <td className="muted">{l.criada_por || "—"}</td>
                  <td className="muted">{l.motivo || "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </TabelaResponsiva>
        <Paginacao pagina={pagina} total={lista.data?.total ?? 0} tamanho={POR_PAGINA} paginar={setPagina} />
      </CorpoDaLista>
      <ClientesDoLote lote={aberto} onClose={() => setAberto(null)} />
    </div>
  );
}

function ClientesDoLote({ lote, onClose }: { lote: Lote | null; onClose: () => void }) {
  const [pagina, setPagina] = useState(1);
  useReiniciarAoTrocar(lote?.id, () => setPagina(1));
  const lista = useQuery({
    queryKey: ["carteira", "lote", lote?.id, pagina],
    enabled: !!lote,
    queryFn: () => api.call(api.client.GET("/carteira/lotes/{id}/clientes", { params: { path: { id: lote!.id }, query: { page: pagina, per_page: POR_PAGINA } } })),
  });
  const itens = lista.data?.items ?? [];
  return (
    <Modal open={!!lote} onClose={onClose} title="Clientes da transferência" footer={<button className="btn" onClick={onClose}>Fechar</button>}>
      {lote && (
        <CorpoDaLista q={lista} oque="os clientes da transferência" vazio={itens.length === 0 ? <Empty title="Nenhum cliente" /> : null}>
          <ul className="carteira-lote" data-testid="carteira-lote-clientes">
            {itens.map((m) => (
              <li key={m.id}>
                <b>{m.pessoa_nome}</b>
                <small className="muted">
                  {m.de_nome || "Sem vendedor"} → {m.para_nome}
                  {m.oportunidades > 0 ? ` · ${m.oportunidades} ${m.oportunidades === 1 ? "oportunidade" : "oportunidades"}` : ""}
                </small>
              </li>
            ))}
          </ul>
          <Paginacao pagina={pagina} total={lista.data?.total ?? 0} tamanho={POR_PAGINA} paginar={setPagina} />
        </CorpoDaLista>
      )}
    </Modal>
  );
}
