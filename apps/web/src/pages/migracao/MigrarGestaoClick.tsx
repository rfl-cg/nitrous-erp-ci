import { msgErro } from "../../lib/erro";
import { useModoUI } from "../../shell/modo-ui";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { type Schemas } from "@nitrous/api-client";
import { ArrowLeft, CheckCircle, ClockCounterClockwise, CloudArrowUp, DownloadSimple, FileXls, Table, Warning } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { lazy, Suspense, useState } from "react";
import { dataHoraBR } from "../../lib/format";
import { api } from "../../lib/session";
import { AreaDeSoltar } from "../../ui/AreaDeSoltar";
import { Field, Modal, Select, Spinner, Tabs, useToast } from "../../ui/ui";
import { useBaixarArquivo } from "../../ui/useBaixarArquivo";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroOpcoes } from "../../ui/ErroCarregar";
import { useLojas } from "../../lib/listas-apoio";
import { radiosTeclado } from "../../ui/useAbasTeclado";
import { TituloDaSecao } from "../configCabeca";
import { useNoCelular } from "../secoesNoCelular";

// I-21: a aba da API carrega só quando aberta
const MigrarPelaAPI = lazy(() => import("./MigrarPelaAPI").then((m) => ({ default: m.MigrarPelaAPI })));

type Lote = Schemas["LoteMigracao"];
type Previa = Schemas["PreviaMigracao"];
type Params = Schemas["ParametrosMigracao"];
type Tipo = Lote["tipo"];

/** Os quatro passos da migração, na ordem em que precisam rodar: contas dependem das pessoas, saldos dos itens. */
const TIPOS: { id: Tipo; titulo: string; desc: string; plural: string; chaves: string[][] }[] = [
  { id: "pessoas", titulo: "Clientes, fornecedores e transportadoras", desc: "CPF/CNPJ, endereço, contatos e limite de crédito.", plural: "cadastros", chaves: [["clientes"], ["fornecedores"], ["transportadoras"]] },
  { id: "itens", titulo: "Produtos e serviços", desc: "Código, código de barras, NCM, unidade, grupo, custo e preço de venda.", plural: "itens", chaves: [["produtos"], ["servicos"]] },
  { id: "saldos", titulo: "Saldos de estoque", desc: "Quantidade de cada produto em uma loja. Importe os produtos antes.", plural: "saldos", chaves: [["produtos"]] },
  { id: "contas", titulo: "Contas a receber e a pagar em aberto", desc: "Vencimento, valor, cliente ou fornecedor e documento. Importe os cadastros antes.", plural: "contas", chaves: [["financeiro"]] },
];

const ACOES: Record<string, string> = { criar: "Entra", atualizar: "Atualiza", atualizar_por_nome: "Atualiza (só pelo nome)", ignorar: "Ignorada", erro: "Com erro" };

export function MigrarGestaoClick() {
  const modoUI = useModoUI();
  const noCelular = useNoCelular();
  const toast = useToast();
  const { baixar, baixando } = useBaixarArquivo();
  const qc = useQueryClient();
  const [passo, setPasso] = useState(1);
  const [tipo, setTipo] = useState<Tipo>("pessoas");
  const [params, setParams] = useState<Params>({ papel: "cliente", tipo_item: "produto", tipo_conta: "receber", loja_id: "" });
  const [lote, setLote] = useState<Lote | null>(null);
  const [mapa, setMapa] = useState<Record<string, string>>({});
  const [previa, setPrevia] = useState<Previa | null>(null);
  const [res, setRes] = useState<Lote | null>(null);
  const [ocupado, setOcupado] = useState(false);
  const [hist, setHist] = useState(false);
  const [retomando, setRetomando] = useState<string | null>(null);
  const [aba, setAba] = useState<"planilha" | "api">(() => (new URLSearchParams(location.search).get("aba") === "api" ? "api" : "planilha"));
  const lojas = useLojas();
  const historico = useQuery({ queryKey: ["migracao-lotes"], enabled: hist, queryFn: () => api.call(api.client.GET("/migracao-gestaoclick/lotes")) });
  const def = TIPOS.find((t) => t.id === tipo)!;


  const enviar = async (file?: File) => {
    if (!file) return;
    setOcupado(true);
    try {
      const qs = new URLSearchParams({ tipo });
      if (tipo === "pessoas") qs.set("papel", params.papel ?? "cliente");
      if (tipo === "itens") qs.set("tipo_item", params.tipo_item ?? "produto");
      if (tipo === "contas") qs.set("tipo_conta", params.tipo_conta ?? "receber");
      if (tipo === "saldos" && params.loja_id) qs.set("loja_id", params.loja_id);
      const l = await api.upload<Lote>(`/migracao-gestaoclick/lotes?${qs}`, file);
      setLote(l);
      setMapa(l.mapeamento);
      setPasso(2);
    } catch (e) {
      toast(msgErro(e, "Não foi possível ler o arquivo."), "erro");
    } finally {
      setOcupado(false);
    }
  };

  const conferir = async () => {
    if (!lote) return;
    setOcupado(true);
    try {
      const p = await api.call(api.client.POST("/migracao-gestaoclick/lotes/{id}/previa", { params: { path: { id: lote.id } }, body: { mapeamento: mapa, parametros: { ...params, loja_id: params.loja_id || undefined } } }));
      setPrevia(p);
      setPasso(3);
    } catch (e) {
      toast(msgErro(e, "Não foi possível conferir a planilha."), "erro");
    } finally {
      setOcupado(false);
    }
  };

  const confirmar = async () => {
    if (!lote) return;
    setOcupado(true);
    try {
      const r = await api.call(api.client.POST("/migracao-gestaoclick/lotes/{id}/confirmar", { params: { path: { id: lote.id } } }));
      setRes(r);
      setPasso(4);
      qc.invalidateQueries({ queryKey: ["migracao-lotes"] });
      for (const k of def.chaves) qc.invalidateQueries({ queryKey: k });
    } catch (e) {
      toast(msgErro(e, "Não foi possível importar."), "erro");
    } finally {
      setOcupado(false);
    }
  };

  /** Lote que ficou "importando" (a importação caiu no meio): confirmar de novo recomeça do bloco que falhou, sem repetir nada. */
  const retomar = async (id: string) => {
    setRetomando(id);
    try {
      const r = await api.call(api.client.POST("/migracao-gestaoclick/lotes/{id}/confirmar", { params: { path: { id } } }));
      toast(`Importação concluída: ${r.criados} novos, ${r.atualizados} atualizados, ${r.com_erro} com erro.`);
      qc.invalidateQueries({ queryKey: ["migracao-lotes"] });
      for (const t of TIPOS) for (const k of t.chaves) qc.invalidateQueries({ queryKey: k });
    } catch (e) {
      toast(msgErro(e, "Não foi possível retomar a importação."), "erro");
    } finally {
      setRetomando(null);
    }
  };

  const relatorio = (id: string) => baixar(`/migracao-gestaoclick/lotes/${id}/relatorio`, { falha: "Não foi possível baixar o relatório de erros." });

  const recomecar = () => {
    setPasso(1);
    setLote(null);
    setPrevia(null);
    setRes(null);
  };

  const campoParametros = (
    <>
      {tipo === "pessoas" && (
        <Field label="A planilha traz">
          <Select
            value={params.papel ?? "cliente"}
            onChange={(e) => setParams({ ...params, papel: e.target.value as Params["papel"] })}
            options={[
              { value: "cliente", label: "Clientes" },
              { value: "fornecedor", label: "Fornecedores" },
              { value: "transportadora", label: "Transportadoras" },
            ]}
            data-testid="param-papel"
          />
        </Field>
      )}
      {tipo === "itens" && (
        <Field label="A planilha traz">
          <Select
            value={params.tipo_item ?? "produto"}
            onChange={(e) => setParams({ ...params, tipo_item: e.target.value as Params["tipo_item"] })}
            options={[
              { value: "produto", label: "Produtos" },
              { value: "servico", label: "Serviços" },
            ]}
            data-testid="param-tipo-item"
          />
        </Field>
      )}
      {tipo === "saldos" && (
        <Field label="Loja que recebe o estoque">
          <Select
            value={params.loja_id ?? ""}
            onChange={(e) => setParams({ ...params, loja_id: e.target.value })}
            placeholder="Loja ativa"
            options={(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))}
            data-testid="param-loja"
          />
          <ErroOpcoes q={lojas} oque="as lojas" />
        </Field>
      )}
      {tipo === "contas" && (
        <Field label="As contas são">
          <Select
            value={params.tipo_conta ?? "receber"}
            onChange={(e) => setParams({ ...params, tipo_conta: e.target.value as Params["tipo_conta"] })}
            options={[
              { value: "receber", label: "A receber (clientes)" },
              { value: "pagar", label: "A pagar (fornecedores)" },
            ]}
            data-testid="param-tipo-conta"
          />
        </Field>
      )}
    </>
  );

  const passos = ["Tipo de dados", "Colunas", "Conferência", "Importação"];
  return (
    <>
      <TituloDaSecao titulo="Migrar do GestãoClick" mesa={
      <div className="page-head reveal" data-m14={modoUI === "desktop" ? undefined : ""}>
        <div>
          <div className="eyebrow">
            <Link to="/configuracoes/lojas" className="back">
              <ArrowLeft className="ic sm" /> Configurações
            </Link>
          </div>
          <h1>Migrar do GestãoClick</h1>
          <div className="sub">
            {aba === "api"
              ? "Importe cadastros, estoque, contas em aberto e o histórico diretamente da API oficial do GestãoClick, com os tokens gerados no sistema de origem."
              : "Importe os dados pelas planilhas exportadas pelo GestãoClick, na ordem: cadastros, itens, saldos e contas em aberto."}
          </div>
        </div>
        {aba === "planilha" && (
          <div className="actions">
            <button className="btn" onClick={() => setHist(true)}>
              <ClockCounterClockwise className="ic" />
              Lotes importados
            </button>
          </div>
        )}
      </div>
      }>
        {aba === "planilha" && (
            <button className="btn" onClick={() => setHist(true)}>
              <ClockCounterClockwise className="ic" />
              Lotes importados
            </button>
        )}
      </TituloDaSecao>
      {noCelular && (
          <p className="muted">
            {aba === "api"
              ? "Importe cadastros, estoque, contas em aberto e o histórico diretamente da API oficial do GestãoClick, com os tokens gerados no sistema de origem."
              : "Importe os dados pelas planilhas exportadas pelo GestãoClick, na ordem: cadastros, itens, saldos e contas em aberto."}
          </p>
      )}

      <Tabs
        className="reveal"
        items={[
          { value: "planilha", label: "Planilhas" },
          { value: "api", label: "Conectar pela API" },
        ]}
        value={aba}
        onChange={(v) => {
          setAba(v);
          const u = new URL(location.href);
          if (v === "api") u.searchParams.set("aba", "api");
          else u.searchParams.delete("aba");
          history.replaceState(history.state, "", u);
        }}
      />

      {aba === "api" ? (
        <Suspense fallback={<Spinner />}>
          <MigrarPelaAPI />
        </Suspense>
      ) : (
      <>
      <ol className="stepper reveal" aria-label="Etapas">
        {passos.map((p, i) => (
          <li key={p} className={i + 1 < passo + 1 ? (i + 1 === passo ? "atual" : "feito") : ""}>
            <span>{i + 1 < passo ? <CheckCircle className="ic" weight="fill" /> : i + 1}</span>
            {p}
          </li>
        ))}
      </ol>

      {passo === 1 && (
        <div className="fsec reveal">
          <header>
            <h2>Dados a importar agora</h2>
            <p>Uma planilha por vez (.xlsx ou .csv, separador ; ou ,). Reimportar a mesma planilha atualiza cadastros e itens, sem duplicar; saldos e contas são incluídos apenas uma vez.</p>
          </header>
          <div className="type-pick" role="radiogroup" aria-label="Tipo de dados" {...radiosTeclado()} style={{ gridTemplateColumns: "repeat(2, minmax(0, 1fr))" }}>
            {TIPOS.map((t, i) => (
              <button key={t.id} type="button" role="radio" aria-checked={tipo === t.id} className={tipo === t.id ? "on" : ""} onClick={() => setTipo(t.id)} data-testid={`tipo-${t.id}`}>
                <b style={{ gridColumn: "1 / -1" }}>
                  {i + 1}. {t.titulo}
                </b>
                <small style={{ gridColumn: "1 / -1" }}>{t.desc}</small>
              </button>
            ))}
          </div>
          <div className="fgrid" style={{ marginTop: 16 }}>
            {campoParametros}
          </div>
          <AreaDeSoltar className="dropzone" classeSobre="over" style={{ marginTop: 16 }} aceita=".xlsx,.csv" onArquivos={(f) => enviar(f[0])} testidArquivo="arquivo-migracao">
            {ocupado ? <Spinner /> : <CloudArrowUp className="ic" style={{ width: 28, height: 28 }} />}
            <div>
              <b>Arraste a planilha para cá</b>
              <small>Arquivo .xlsx ou .csv de até 15 MB e 10.000 linhas</small>
            </div>
            <span className="btn primary">
              <FileXls className="ic" />
              Selecionar arquivo
            </span>
          </AreaDeSoltar>
        </div>
      )}

      {passo === 2 && lote && (
        <div className="fsec reveal">
          <header>
            <h2>Confira as colunas</h2>
            <p>
              {lote.arquivo} · {lote.total} linhas. As colunas são associadas pelo nome; ajuste se necessário. Campos com * são obrigatórios.
            </p>
          </header>
          <div className="fgrid" style={{ marginBottom: 12 }}>
            {campoParametros}
          </div>
          <div className="map-list">
            {lote.colunas.map((c, i) => (
              <div className="map-row" key={c + i}>
                <div>
                  <b>{c}</b>
                  <small className="muted ell">{lote.amostra.map((l) => l[i]).filter(Boolean).slice(0, 2).join(" · ") || "vazio"}</small>
                </div>
                <Table className="ic muted" />
                <select className="mini" value={mapa[c] ?? ""} onChange={(e) => setMapa({ ...mapa, [c]: e.target.value })} aria-label={`Campo para ${c}`}>
                  <option value="">Não importar</option>
                  {lote.campos.map((f) => (
                    <option key={f.chave} value={f.chave} disabled={Object.entries(mapa).some(([k, v]) => v === f.chave && k !== c)}>
                      {f.nome}
                      {f.obrigatorio ? " *" : ""}
                    </option>
                  ))}
                </select>
              </div>
            ))}
          </div>
          <div className="adv-foot">
            <button className="btn ghost" onClick={recomecar}>
              Voltar
            </button>
            <button className="btn primary" onClick={conferir} disabled={ocupado} data-testid="conferir-migracao">
              {ocupado ? "Conferindo…" : "Conferir dados"}
            </button>
          </div>
        </div>
      )}

      {passo === 3 && previa && (
        <div className="fsec reveal">
          <header>
            <h2>Confira antes de importar</h2>
            <p>Nada foi salvo ainda. Esta é a simulação da importação completa.</p>
          </header>
          <div className="stats" data-testid="previa-numeros" style={{ marginTop: 12 }}>
            <div className="stat">
              <div className="l">Novos</div>
              <div className="v up" data-testid="previa-criar">
                {previa.criar}
              </div>
            </div>
            <div className="stat">
              <div className="l">Atualizações</div>
              <div className="v" data-testid="previa-atualizar">
                {previa.atualizar}
              </div>
            </div>
            <div className="stat">
              <div className="l">Ignoradas (saldo zero)</div>
              <div className="v">{previa.ignoradas}</div>
            </div>
            <div className="stat">
              <div className="l">Com erro (não importadas)</div>
              <div className="v" style={{ color: previa.com_erro ? "var(--danger)" : undefined }} data-testid="previa-erros">
                {previa.com_erro}
              </div>
            </div>
          </div>
          {previa.atualizar_por_nome > 0 && (
            <p className="muted" style={{ marginTop: 12 }} data-testid="previa-por-nome">
              <Warning className="ic sm" /> {previa.atualizar_por_nome} {previa.atualizar_por_nome === 1 ? "linha atualiza um cadastro encontrado" : "linhas atualizam cadastros encontrados"} apenas pelo nome, por não terem CPF/CNPJ. Confira na lista abaixo se são as mesmas pessoas.
            </p>
          )}
          {previa.erros.length > 0 && (
            <div className="table-wrap" style={{ maxHeight: 320, overflow: "auto", marginTop: 12 }}>
              <TabelaResponsiva rotulo="Linhas com erro" semEnvoltorioDesktop><table>
                <thead>
                  <tr>
                    <th>Linha</th>
                    <th>Coluna</th>
                    <th>Registro</th>
                    <th>Motivo</th>
                  </tr>
                </thead>
                <tbody>
                  {previa.erros.map((e, i) => (
                    <tr key={i} className="linha-erro">
                      <td className="num muted">{e.linha}</td>
                      <td>{e.coluna || "—"}</td>
                      <td>{e.ref || "—"}</td>
                      <td>
                        <span className="erro-txt">
                          <Warning className="ic sm" /> {e.mensagem}
                        </span>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table></TabelaResponsiva>
            </div>
          )}
          {previa.exemplos.length > 0 && (
            <details style={{ marginTop: 12 }}>
              <summary className="muted">Primeiras linhas</summary>
              <TabelaResponsiva rotulo="Primeiras linhas" semEnvoltorioDesktop><table>
                <tbody>
                  {previa.exemplos.map((l) => (
                    <tr key={l.linha}>
                      <td className="num muted">{l.linha}</td>
                      <td>{l.ref || "—"}</td>
                      <td>{ACOES[l.acao] ?? l.acao}</td>
                    </tr>
                  ))}
                </tbody>
              </table></TabelaResponsiva>
            </details>
          )}
          <div className="adv-foot">
            <button className="btn ghost" onClick={() => setPasso(2)}>
              Voltar
            </button>
            <button className="btn primary" onClick={confirmar} disabled={ocupado || previa.criar + previa.atualizar === 0} data-testid="confirmar-migracao">
              {ocupado ? "Importando…" : `Importar ${previa.criar + previa.atualizar} linhas`}
            </button>
          </div>
        </div>
      )}

      {passo === 4 && res && (
        <div className="fsec reveal" style={{ textAlign: "center", padding: 40 }} data-testid="migracao-concluida">
          <CheckCircle className="ic" weight="fill" style={{ width: 40, height: 40, color: "var(--success)" }} />
          <h2 style={{ marginTop: 10 }}>
            {res.criados} novos · {res.atualizados} atualizados
          </h2>
          {res.com_erro > 0 && <p className="muted">{res.com_erro} linhas não importadas. Baixe o relatório, corrija na planilha e importe novamente.</p>}
          <div style={{ display: "flex", gap: 8, justifyContent: "center", marginTop: 16 }}>
            {res.com_erro > 0 && (
              <button className="btn" onClick={() => relatorio(res.id)} disabled={baixando} data-testid="baixar-relatorio">
                <DownloadSimple className="ic" />
                Relatório de erros (CSV)
              </button>
            )}
            <button className="btn primary" onClick={recomecar}>
              Migrar outra planilha
            </button>
          </div>
        </div>
      )}

      </>
      )}

      <Modal open={hist} onClose={() => setHist(false)} title="Lotes importados" wide>
        <AvisoAtualizar q={historico} />
        <CorpoDaLista
          q={historico}
          oque="os lotes importados"
          vazio={(historico.data ?? []).length === 0 ? <p className="muted">Nenhum lote ainda.</p> : null}
        >
          <TabelaResponsiva rotulo="Lotes importados" semEnvoltorioDesktop><table>
            <thead>
              <tr>
                <th>Arquivo</th>
                <th>Tipo</th>
                <th>Data</th>
                <th>Novos</th>
                <th>Atualizados</th>
                <th>Com erro</th>
                <th>Situação</th>
              </tr>
            </thead>
            <tbody>
              {(historico.data ?? []).map((h) => (
                <tr key={h.id}>
                  <td>{h.arquivo}</td>
                  <td>{TIPOS.find((t) => t.id === h.tipo)?.plural ?? h.tipo}</td>
                  <td className="num muted">{dataHoraBR(h.criado_em)}</td>
                  <td className="num">{h.criados}</td>
                  <td className="num">{h.atualizados}</td>
                  <td className="num">{h.com_erro}</td>
                  <td>
                    {h.status === "concluida" ? (
                      <span className="status s-ok">Concluído</span>
                    ) : h.status === "importando" ? (
                      <span className="status s-draft">Interrompido</span>
                    ) : (
                      <span className="status s-draft">Não concluído</span>
                    )}
                  </td>
                  <td>
                    {h.status === "importando" && (
                      <button className="btn" onClick={() => retomar(h.id)} disabled={retomando === h.id} data-testid="retomar-lote">
                        {retomando === h.id ? "Retomando…" : "Retomar"}
                      </button>
                    )}
                    {h.status === "concluida" && h.com_erro > 0 && (
                      <button className="btn ghost" onClick={() => relatorio(h.id)} disabled={baixando}>
                        <DownloadSimple className="ic" /> Erros
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table></TabelaResponsiva>
        </CorpoDaLista>
      </Modal>
    </>
  );
}
