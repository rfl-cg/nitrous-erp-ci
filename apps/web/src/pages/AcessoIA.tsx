import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api, useCan } from "../lib/session";
import { ErroCarregar, ErroOpcoes } from "../ui/ErroCarregar";
import { Field, Select, Spinner, useToast } from "../ui/ui";
import { useSujeitosAcesso } from "./AcessoCampos";

type Rascunho = { versao: number; modulos: string[]; propostas: string[]; herda: boolean; dias: number };
type Perfil = { catalogo: Record<string, string>; propostas: Record<string, string>; efetivos: string[]; rascunho: Rascunho };
type Uso = { total_microusd: number; itens: { chave: string; chamadas: number; custo_microusd: number }[] };

async function consultar<T>(rota: string, dados?: Rascunho): Promise<T> {
  const resposta = await api.fetch(new Request("/v1" + rota, dados ? {
    method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify(dados),
  } : {}));
  if (!resposta.ok) throw new Error(resposta.status === 409 ? "O rascunho mudou. Recarregue para revisar." : "Não foi possível acessar o perfil de IA.");
  return resposta.json();
}

export default function AcessoIA() {
  const can = useCan();
  const [tipo, tipoDe] = useState<"grupo" | "usuario">("grupo");
  const [id, selecionar] = useState("");
  const { grupos, pessoas, opcoes } = useSujeitosAcesso(tipo);
  const rota = "/acesso/ia?" + new URLSearchParams({ sujeito_tipo: tipo, sujeito_id: id });
  const perfil = useQuery({ queryKey: [rota], queryFn: () => consultar<Perfil>(rota), enabled: !!id });
  return <section className="acesso-campos" aria-label="Perfil de IA">
    <h3>Perfil de IA</h3>
    <p className="muted">A IA só pode usar o que a pessoa já tem permissão para fazer. Salvar um rascunho não altera o acesso atual.</p>
    <div className="cmp-escolha">
      <Field label="Perfil de"><Select value={tipo} onChange={e => { tipoDe(e.target.value === "grupo" ? "grupo" : "usuario"); selecionar(""); }}
        options={[{ label: "Grupo", value: "grupo" }, { label: "Pessoa", value: "usuario" }]} /></Field>
      <Field label={tipo === "grupo" ? "Grupo" : "Pessoa"}><Select placeholder="Escolha" value={id} onChange={e => selecionar(e.target.value)} options={opcoes} /></Field>
    </div>
    <ErroOpcoes q={tipo === "grupo" ? grupos : pessoas} oque="as opções de acesso" />
    {id && (perfil.isPending ? <Spinner /> : perfil.data ? <Editor key={rota + ":" + perfil.data.rascunho.versao} rota={rota} perfil={perfil.data} /> : <ErroCarregar q={perfil} oque="o perfil de IA" />)}
    {(can("ia.ver") || can("config.ia")) && <UsoIA />}
  </section>;
}

function Editor({ perfil, rota }: { perfil: Perfil; rota: string }) {
  const [r, editar] = useState(perfil.rascunho);
  const [erro, avisar] = useState("");
  const [salvando, ocupar] = useState(false);
  const qc = useQueryClient();
  const toast = useToast();
  async function salvar() {
    ocupar(true);
    try {
      qc.setQueryData([rota], await consultar<Perfil>(rota, r));
      toast("Rascunho salvo.");
    } catch (e) { avisar((e as Error).message); } finally { ocupar(false); }
  }
  function escolhas(campo: "modulos" | "propostas", itens: Record<string, string>) {
    return Object.entries(itens).map(([chave, nome]) => <label key={chave} className="cmp-linha">
      <span className="cmp-nome">{nome.replaceAll("_", " ")}</span>
      <input type="checkbox" checked={r[campo].includes(chave)} onChange={e => editar({ ...r, [campo]: e.target.checked ? [...r[campo], chave] : r[campo].filter(x => x !== chave) })} />
    </label>);
  }
  return <div className="cmp-bloco">
    {perfil.efetivos.length > 0 && <p>Módulos da pessoa segundo as regras salvas — {perfil.efetivos.map(m => perfil.catalogo[m] ?? "Núcleo").join(", ")}</p>}
    <label className="cmp-linha">Herdar módulos e propostas<input type="checkbox" checked={r.herda} onChange={e => editar({ ...r, herda: e.target.checked })} /></label>
    {!r.herda && <><h3>Módulos</h3>{escolhas("modulos", perfil.catalogo)}
      <h3>Propostas</h3>{escolhas("propostas", perfil.propostas)}</>}
    <label className="cmp-linha">Histórico em dias (vazio para herdar)<input type="number" min="1" max="365" value={r.dias || ""} onChange={e => editar({ ...r, dias: Number(e.target.value) })} /></label>
    {erro && <p role="alert">{erro}</p>}
    <button type="button" className="btn primary" disabled={salvando || r.dias < 0 || r.dias > 365 || !Number.isInteger(r.dias)} onClick={salvar}>Salvar rascunho</button>
  </div>;
}

function UsoIA() {
  const [por, agrupar] = useState("canal");
  const q = useQuery({ queryKey: ["uso-ia", por], queryFn: () => consultar<Uso>("/ia/uso/relatorio?agrupar=" + por) });
  const usd = (n: number) => (n / 1e6).toLocaleString("pt-BR", { style: "currency", currency: "USD", maximumFractionDigits: 6 });
  return <div className="cmp-bloco"><h3>Uso de IA</h3>
    <Field label="Agrupar por"><Select value={por} onChange={e => agrupar(e.target.value)} options={["Canal", "Origem", "Grupo", "Pessoa"].map(label => ({ label, value: label.toLowerCase() }))} /></Field>
    {q.isPending ? <Spinner /> : !q.data ? <ErroCarregar q={q} oque="o uso de IA" /> : <>
      <p>Total do mês — {usd(q.data.total_microusd)}</p>
      {por === "grupo" && <p>Uma chamada pode contar para vários grupos. O total conta cada chamada uma vez.</p>}
      {q.data.itens.map(i => <div className="cmp-linha" key={i.chave}><span className="cmp-nome">{i.chave}</span><span>{i.chamadas} chamadas · {usd(i.custo_microusd)}</span></div>)}
    </>}
  </div>;
}
