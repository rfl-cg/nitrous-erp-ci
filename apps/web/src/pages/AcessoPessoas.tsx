import { useQuery, useQueryClient } from "@tanstack/react-query";
import { lazy, Suspense, useEffect, useState } from "react";
import { dataLocal } from "../lib/datas";
import { msgErro } from "../lib/erro";
import { api, useCan } from "../lib/session";
import { ErroCarregar, ErroOpcoes, estadoDaLista } from "../ui/ErroCarregar";
import { CarregarMais, TabelaResponsiva } from "../ui/ListaCartoes";
import { useDebouncedValor } from "../lib/debounce";
import { useListaPaginada } from "../lib/useListaPaginada";
import { Empty, Field, Input, Modal, Select, Spinner, useToast } from "../ui/ui";
import { useAcoesAcesso } from "./useAcoesAcesso";
import { useAcaoUnica } from "../ui/useAcaoUnica";
import { linhaClicavel } from "../ui/linhaClicavel";
import { CelulaAbrir } from "../ui/LinkLinha";
import { Segmentado } from "./GrupoMatriz";
import "./GrupoMatriz.css";

// Aba «Pessoas» dos grupos de acesso (PERM-22, docs/modulos/permissoes-v2.md §6 e §24): grupos adicionais com vigência, ajustes individuais
// (herda · liga · desliga, com motivo) e a visão efetiva com a origem de cada ação. O grupo principal continua sendo escolhido no cadastro
// da pessoa. Ninguém altera o próprio acesso (o servidor recusa com «acesso_proprio»).

const SessoesPessoa = lazy(() => import("./SessoesAparelhos").then((m) => ({ default: m.SessoesPessoa })));

type Ajuste = { acao: string; efeito: "liga" | "desliga"; motivo: string };
type Adicional = { grupo_id: string; valido_de: string; valido_ate: string; motivo: string };

const dia = (iso?: string | null) => (iso ? dataLocal(new Date(iso)) : "");
const inicioDoDia = (d: string) => (d ? new Date(`${d}T00:00:00`).toISOString() : undefined);
const fimDoDia = (d: string) => (d ? new Date(`${d}T23:59:59`).toISOString() : undefined);

const MODO: Record<string, string> = { compat: "Compat", sombra: "Sombra", ativo: "Ativo" };
const ORIGEM_TEXTO: Record<string, string> = {
  "permissao.concedida": "Concedida",
  "permissao.negada": "Negada",
  "permissao.negada_restricao": "Negada por restrição",
  "permissao.negada_grupo": "Negada por grupo",
  "permissao.ajuste_liga": "Ligada por ajuste",
  "permissao.ajuste_desliga": "Desligada por ajuste",
};

const POR_PAGINA_PESSOAS = 50;

export function AcessoPessoas() {
  const [busca, setBusca] = useState("");
  const [aberta, setAberta] = useState<string | null>(null);
  const q = useDebouncedValor(busca.trim(), 250);
  // PERM-22b: busca e páginas no servidor; o total vem no cabeçalho (o corpo segue o vetor, que os seletores de pessoa leem inteiro)
  const lista = useListaPaginada(["acesso-pessoas", "pagina", q], async (page, per_page) => {
    const { data, response } = await api.callResposta(api.client.GET("/acesso/pessoas", { params: { query: { q: q || undefined, page, per_page } } }));
    return { items: data, page, total: Number(response.headers.get("X-Total-Count") ?? data.length) };
  }, { porPagina: POR_PAGINA_PESSOAS, manterAnterior: true });
  const pessoas = lista.data?.items ?? [];
  return (
    <div className="acesso-pessoas" data-testid="acesso-pessoas">
      <p className="muted">
        Além do grupo principal (escolhido no cadastro da pessoa), cada pessoa pode ter grupos adicionais, com data de início e fim, e ajustes individuais: <b>liga</b> uma ação ou <b>desliga</b> outra, sempre com motivo. Só valem nos módulos em modo ativo.
      </p>
      <Field label="Buscar pessoa">
        <Input value={busca} onChange={(e) => setBusca(e.target.value)} placeholder="Nome, e-mail ou grupo" data-testid="pessoas-busca" />
      </Field>
      {estadoDaLista(lista, false) === "erro" ? (
        <ErroCarregar q={lista} oque="as pessoas" />
      ) : lista.isPending ? (
        <Spinner />
      ) : pessoas.length === 0 ? (
        <Empty title="Nenhuma pessoa encontrada" />
      ) : (
        <div className="table-wrap">
          <TabelaResponsiva rotulo="Acesso das pessoas" semEnvoltorioDesktop>
            <table>
              <thead>
                <tr>
                  <th>Pessoa</th>
                  <th>Grupo principal</th>
                  <th>Grupos adicionais</th>
                  <th>Ajustes</th>
                  <th>Ações</th>
                </tr>
              </thead>
              <tbody>
                {pessoas.map((p) => (
                  <tr key={p.id} {...linhaClicavel(() => setAberta(p.id))} className="ap-clicavel" data-testid={`pessoa-${p.email}`}>
                    <td className="cell-name" data-label="Pessoa">
                      <b>
                        <CelulaAbrir aoAbrir={() => setAberta(p.id)}>{p.nome}</CelulaAbrir>
                      </b>
                      <small>{p.email}{!p.ativo && " · inativa"}</small>
                    </td>
                    <td data-label="Grupo principal">{p.grupo}</td>
                    <td className="num" data-label="Grupos adicionais">{p.grupos_adicionais}</td>
                    <td className="num" data-label="Ajustes">{p.ajustes}</td>
                    <td data-label="Ações">
                      <button className="btn" onClick={(e) => { e.stopPropagation(); setAberta(p.id); }}>Acesso</button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </TabelaResponsiva>
          <CarregarMais lista={lista} />
        </div>
      )}
      {aberta && <AcessoDaPessoa id={aberta} aoFechar={() => setAberta(null)} />}
    </div>
  );
}

function AcessoDaPessoa({ id, aoFechar }: { id: string; aoFechar: () => void }) {
  const toast = useToast();
  const qc = useQueryClient();
  const pessoa = useQuery({ queryKey: ["acesso-pessoa", id], queryFn: () => api.call(api.client.GET("/acesso/pessoas/{id}", { params: { path: { id } } })) });
  const grupos = useQuery({ queryKey: ["grupos"], queryFn: () => api.call(api.client.GET("/grupos-acesso")) });
  const { catalogo, acoes } = useAcoesAcesso();
  const efetivo = useQuery({ queryKey: ["acesso-efetivo", id], queryFn: () => api.call(api.client.GET("/acesso/pessoas/{id}/efetivo", { params: { path: { id } } })) });
  const [adicionais, setAdicionais] = useState<Adicional[]>([]);
  const [ajustes, setAjustes] = useState<Ajuste[]>([]);
  const [erroGrupos, setErroGrupos] = useState("");
  const [erroAjustes, setErroAjustes] = useState("");
  const [filtroEfetivo, setFiltroEfetivo] = useState("");
  const [soDiferencas, setSoDiferencas] = useState(false);
  const can = useCan();
  useEffect(() => {
    if (!pessoa.data) return;
    setAdicionais(pessoa.data.grupos.map((g) => ({ grupo_id: g.grupo_id, valido_de: dia(g.valido_de), valido_ate: dia(g.valido_ate), motivo: g.motivo ?? "" })));
    setAjustes(pessoa.data.ajustes.map((a) => ({ acao: a.acao, efeito: a.efeito, motivo: a.motivo })));
  }, [pessoa.data]);
  const proprio = !!pessoa.data?.proprio;
  const opcoesGrupo = (grupos.data ?? []).filter((g) => !g.sistema && g.id !== pessoa.data?.grupo_id).map((g) => ({ value: g.id, label: `${g.nome}${g.tipo && g.tipo !== "papel" ? ` (${g.tipo === "restricao" ? "restrição" : "complemento"})` : ""}` }));
  const depois = () => {
    qc.invalidateQueries({ queryKey: ["acesso-pessoa", id] });
    qc.invalidateQueries({ queryKey: ["acesso-efetivo", id] });
    qc.invalidateQueries({ queryKey: ["acesso-pessoas"] });
  };
  const salvarGrupos = async () => {
    setErroGrupos("");
    try {
      await api.call(
        api.client.PUT("/acesso/pessoas/{id}/grupos", {
          params: { path: { id } },
          body: { grupos: adicionais.filter((a) => a.grupo_id).map((a) => ({ grupo_id: a.grupo_id, valido_de: inicioDoDia(a.valido_de), valido_ate: fimDoDia(a.valido_ate), motivo: a.motivo.trim() || undefined })) },
        }),
      );
      depois();
      toast("Grupos adicionais salvos.");
    } catch (e) {
      setErroGrupos(msgErro(e, "Não foi possível salvar os grupos adicionais."));
    }
  };
  const salvarAjustes = async () => {
    setErroAjustes("");
    try {
      await api.call(api.client.PUT("/acesso/pessoas/{id}/ajustes", { params: { path: { id } }, body: { ajustes: ajustes.filter((a) => a.acao).map((a) => ({ ...a, motivo: a.motivo.trim() })) } }));
      depois();
      toast("Ajustes individuais salvos.");
    } catch (e) {
      setErroAjustes(msgErro(e, "Não foi possível salvar os ajustes."));
    }
  };
  const { executar: execGrupos, ocupado: ocupadoGrupos } = useAcaoUnica(salvarGrupos);
  const { executar: execAjustes, ocupado: ocupadoAjustes } = useAcaoUnica(salvarAjustes);
  const modos = pessoa.data?.modos ?? {};
  const linhas = (efetivo.data?.linhas ?? []).filter((l) => (!filtroEfetivo || `${l.nome} ${l.chave} ${l.modulo}`.toLowerCase().includes(filtroEfetivo.toLowerCase())) && (!soDiferencas || l.compat !== l.em_vigor || !!l.ajuste || l.codigo.includes("negada")));
  const alterarAd = (i: number, parcial: Partial<Adicional>) => setAdicionais((l) => l.map((x, k) => (k === i ? { ...x, ...parcial } : x)));
  const alterarAj = (i: number, parcial: Partial<Ajuste>) => setAjustes((l) => l.map((x, k) => (k === i ? { ...x, ...parcial } : x)));
  return (
    <Modal open onClose={aoFechar} wide title={pessoa.data ? `Acesso de ${pessoa.data.nome}` : "Acesso da pessoa"}>
      {pessoa.isPending ? <Spinner /> : !pessoa.data ? <ErroCarregar q={pessoa} oque="o acesso da pessoa" /> : (
        <div data-testid="acesso-pessoa-modal">
          <p>
            Grupo principal: <b>{pessoa.data.grupo}</b>
            {Object.keys(modos).length > 0 ? <> · Módulos com controle novo: {Object.entries(modos).map(([m, v]) => <span key={m} className="ap-chip ap-chip-modo">{m === "*" ? "todos" : m}: {MODO[v] ?? v}</span>)}</> : <> · A empresa ainda usa só o grupo principal (modo compat).</>}
          </p>
          {proprio && <div className="alert" role="alert" data-testid="acesso-proprio">Você não pode alterar o próprio acesso. Peça a outra pessoa com permissão para gerenciar grupos.</div>}

          <section className="ap-bloco" aria-label="Grupos adicionais" data-testid="ap-grupos">
            <h3>Grupos adicionais</h3>
            <p className="muted">Complementos somam permissões; restrições só negam. A vigência é opcional.</p>
            <ErroOpcoes q={grupos} oque="os grupos" />
            {adicionais.map((a, i) => (
              <div className="ap-linha" key={i} data-testid={`ap-grupo-${i}`}>
                <Field label="Grupo">
                  <Select value={a.grupo_id} placeholder="Escolha o grupo" disabled={proprio} onChange={(e) => alterarAd(i, { grupo_id: e.target.value })} options={opcoesGrupo} data-testid={`ap-grupo-${i}-grupo`} />
                </Field>
                <Field label="Válido de">
                  <Input type="date" value={a.valido_de} disabled={proprio} onChange={(e) => alterarAd(i, { valido_de: e.target.value })} />
                </Field>
                <Field label="Válido até">
                  <Input type="date" value={a.valido_ate} disabled={proprio} onChange={(e) => alterarAd(i, { valido_ate: e.target.value })} />
                </Field>
                <Field label="Motivo (opcional)">
                  <Input value={a.motivo} maxLength={300} disabled={proprio} onChange={(e) => alterarAd(i, { motivo: e.target.value })} />
                </Field>
                <button className="btn" type="button" disabled={proprio} onClick={() => setAdicionais((l) => l.filter((_, k) => k !== i))} data-testid={`ap-grupo-${i}-remover`}>Remover</button>
              </div>
            ))}
            {erroGrupos && <p role="alert" data-testid="ap-erro-grupos">{erroGrupos}</p>}
            <div className="ap-acoes">
              <button className="btn" type="button" disabled={proprio} onClick={() => setAdicionais((l) => [...l, { grupo_id: "", valido_de: "", valido_ate: "", motivo: "" }])} data-testid="ap-grupo-adicionar">Adicionar grupo</button>
              <button className="btn primary" type="button" disabled={proprio || ocupadoGrupos} aria-busy={ocupadoGrupos} onClick={execGrupos} data-testid="ap-grupos-salvar">Salvar grupos</button>
            </div>
          </section>

          <section className="ap-bloco" aria-label="Ajustes individuais" data-testid="ap-ajustes">
            <h3>Ajustes individuais</h3>
            <p className="muted"><b>Herda</b> = sem ajuste (a ação não aparece aqui). <b>Liga</b> dá a ação e passa por cima de um «nega» de grupo comum, mas não de uma restrição. <b>Desliga</b> nega a ação. O motivo é obrigatório.</p>
            <ErroOpcoes q={catalogo} oque="as ações" />
            {ajustes.map((a, i) => (
              <div className="ap-linha ajuste" key={i} data-testid={`ap-ajuste-${i}`}>
                <Field label="Ação">
                  <Select value={a.acao} placeholder="Escolha a ação" disabled={proprio} onChange={(e) => alterarAj(i, { acao: e.target.value })} options={acoes} data-testid={`ap-ajuste-${i}-acao`} />
                </Field>
                <Field label="Efeito" como="grupo">
                  <Segmentado rotulo={`Efeito do ajuste ${i + 1}`} valor={a.efeito} testid={`ap-ajuste-${i}-efeito`} desativado={proprio} aoEscolher={(v) => alterarAj(i, { efeito: v })} opcoes={[{ v: "liga", t: "✓ Liga", dica: "Dá a ação a esta pessoa" }, { v: "desliga", t: "⊘ Desliga", dica: "Nega a ação a esta pessoa" }]} />
                </Field>
                <Field label="Motivo" req>
                  <Input value={a.motivo} maxLength={300} disabled={proprio} onChange={(e) => alterarAj(i, { motivo: e.target.value })} data-testid={`ap-ajuste-${i}-motivo`} />
                </Field>
                <button className="btn" type="button" disabled={proprio} onClick={() => setAjustes((l) => l.filter((_, k) => k !== i))} data-testid={`ap-ajuste-${i}-herdar`}>Herdar</button>
              </div>
            ))}
            {ajustes.length === 0 && <p className="muted">Nenhum ajuste: tudo herda dos grupos.</p>}
            {erroAjustes && <p role="alert" data-testid="ap-erro-ajustes">{erroAjustes}</p>}
            <div className="ap-acoes">
              <button className="btn" type="button" disabled={proprio} onClick={() => setAjustes((l) => [...l, { acao: "", efeito: "liga", motivo: "" }])} data-testid="ap-ajuste-adicionar">Adicionar ajuste</button>
              <button className="btn primary" type="button" disabled={proprio || ocupadoAjustes} aria-busy={ocupadoAjustes} onClick={execAjustes} data-testid="ap-ajustes-salvar">Salvar ajustes</button>
            </div>
          </section>

          {!proprio && can("usuarios.sessoes") && <Suspense fallback={<Spinner />}><SessoesPessoa id={id} /></Suspense>}

          <section className="ap-bloco" aria-label="Visão efetiva" data-testid="ap-efetivo">
            <h3>Visão efetiva</h3>
            <p className="muted">Cada ação com o que valia (grupo principal), o que as camadas novas dão e o que vale hoje, com a origem da decisão.</p>
            <Field label="Filtrar ações">
              <Input value={filtroEfetivo} onChange={(e) => setFiltroEfetivo(e.target.value)} placeholder="Ex.: excluir, vendas" data-testid="ap-efetivo-busca" />
            </Field>
            <label className="ck"><input type="checkbox" checked={soDiferencas} onChange={(e) => setSoDiferencas(e.target.checked)} data-testid="ap-efetivo-diferencas" /> Só o que mudou ou foi negado</label>
            {efetivo.isPending ? <Spinner /> : <ErroOpcoes q={efetivo} oque="a visão efetiva" />}
            {linhas.slice(0, 400).map((l) => (
              <div className="ap-efetiva-linha" key={l.chave} data-testid={`ap-efetivo-${l.chave}`}>
                <div className="ap-efetiva-nome">
                  <b>{l.nome}</b> <small className="muted mono">{l.chave}</small>
                  <div><small className="muted">{ORIGEM_TEXTO[l.codigo] ?? l.codigo}{l.origem?.nome ? ` · ${l.origem.nome}` : ""}{l.ajuste ? ` · ajuste: ${l.ajuste}` : ""}</small></div>
                </div>
                <div className="ap-chips">
                  <span className={`ap-chip ${l.em_vigor ? "ok" : "no"}`} data-testid={`ap-efetivo-${l.chave}-vigor`}>{l.em_vigor ? "Vale" : "Não vale"}</span>
                  <span className="ap-chip">hoje: {l.compat ? "sim" : "não"}</span>
                  <span className="ap-chip">novo: {l.novo ? "sim" : "não"}</span>
                  <span className="ap-chip">{MODO[l.modo] ?? l.modo}</span>
                </div>
              </div>
            ))}
            {linhas.length > 400 && <p className="muted">Mostrando 400 de {linhas.length} ações. Use o filtro para achar as demais.</p>}
          </section>
        </div>
      )}
    </Modal>
  );
}
