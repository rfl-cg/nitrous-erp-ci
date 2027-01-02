import type { Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";
import { msgErro } from "../lib/erro";
import { api } from "../lib/session";
import { ErroCarregar, ErroOpcoes } from "../ui/ErroCarregar";
import { Empty, Field, Select, Spinner, useToast } from "../ui/ui";
import { useAcaoUnica } from "../ui/useAcaoUnica";
import { Segmentado } from "./GrupoMatriz";
import "./GrupoMatriz.css";
import "./AcessoCampos.css";
import { quemRecebe, usePerguntaNoCelular } from "./secoesNoCelular";

// Aba «Campos» dos grupos de acesso (PERM-17, docs/modulos/permissoes-v2.md §13): o modo de cada classe de campo sensível para a
// empresa, um grupo ou uma pessoa. Sem escolha, herda. Só vale nos módulos em modo «ativo»; nos demais vale a regra de hoje.

type Tipo = "empresa" | "grupo" | "usuario";
type Modo = Schemas["AcessoCampo"]["modo"];

const TIPOS: { v: Tipo; t: string; dica: string }[] = [
  { v: "empresa", t: "Empresa", dica: "Aplica-se a todos, exceto quando o grupo ou a pessoa definir outra regra" },
  { v: "grupo", t: "Grupo", dica: "Modo do grupo de acesso" },
  { v: "usuario", t: "Pessoa", dica: "Apenas desta pessoa (substitui o dos grupos)" },
];
const MODOS: Record<Modo, string> = { ver: "Ver", revelar: "Mascarado, pode mostrar", mascarar: "Sempre mascarado", ocultar: "Oculto" };
const MODO_MOTOR: Record<string, string> = { compat: "Compat", sombra: "Sombra", ativo: "Ativo" };

export function AcessoCampos() {
  const [tipo, setTipo] = useState<Tipo>("empresa");
  const [sujeito, setSujeito] = useState("");
  const catalogo = useQuery({ queryKey: ["campos-catalogo"], queryFn: () => api.call(api.client.GET("/acesso/campos/catalogo")) });
  const {grupos,pessoas,opcoes}=useSujeitosAcesso(tipo);
  const escolher = (t: Tipo) => {
    setTipo(t);
    setSujeito("");
  };
  return (
    <div className="acesso-campos" data-testid="acesso-campos">
      <p className="muted">
        Quem vê CPF, telefone, custo, comissão e crédito. <b>Mascarado</b> mostra apenas parte do dado; <b>pode mostrar</b> acrescenta o botão «Mostrar», que fica registrado. A regra da pessoa prevalece sobre a dos grupos, e a dos grupos sobre a da empresa. Válido apenas nos módulos em modo ativo; custo continua exigindo a permissão «Ver custo».
      </p>
      <div className="cmp-escolha">
        <Field label="Campos de" como="grupo">
          <Segmentado rotulo="Campos de" valor={tipo} testid="cmp-tipo" opcoes={TIPOS} aoEscolher={escolher} />
        </Field>
        {tipo !== "empresa" && (
          <Field label={tipo === "grupo" ? "Grupo" : "Pessoa"}>
            <Select value={sujeito} placeholder="Selecione" onChange={(e) => setSujeito(e.target.value)} options={opcoes} data-testid="cmp-sujeito" />
          </Field>
        )}
      </div>
      {tipo === "grupo" && <ErroOpcoes q={grupos} oque="os grupos" />}
      {tipo === "usuario" && <ErroOpcoes q={pessoas} oque="as pessoas" />}
      {catalogo.isPending ? <Spinner /> : !catalogo.data ? <ErroCarregar q={catalogo} oque="o catálogo de campos" /> : tipo !== "empresa" && !sujeito ? (
        <Empty title="Selecione a quem se aplica a regra" />
      ) : (
        <Editor key={`${tipo}:${sujeito}`} tipo={tipo} sujeitoId={tipo === "empresa" ? undefined : sujeito} catalogo={catalogo.data} />
      )}
    </div>
  );
}

function Editor({ tipo, sujeitoId, catalogo }: { tipo: Tipo; sujeitoId?: string; catalogo: Schemas["InfoClasse"][] }) {
  const toast = useToast();
  const qc = useQueryClient();
  const chave = ["campos", tipo, sujeitoId ?? "empresa"];
  const dados = useQuery({
    queryKey: chave,
    queryFn: () => api.call(api.client.GET("/acesso/campos", { params: { query: { sujeito_tipo: tipo, ...(sujeitoId ? { sujeito_id: sujeitoId } : {}) } } })),
  });
  const [modos, setModos] = useState<Record<string, Modo | "">>({});
  const [erro, setErro] = useState("");
  const pergunta = usePerguntaNoCelular();
  useEffect(() => {
    if (!dados.data) return;
    setModos(Object.fromEntries(dados.data.campos.map((c) => [c.classe, c.modo])));
    setErro("");
  }, [dados.data]);
  const salvar = async () => {
    if (!(await pergunta.perguntar("Alterar a visibilidade dos campos?", `A alteração do que se vê em CPF, telefone, custo, comissão e crédito vale para ${quemRecebe(tipo, dados.data?.nome)}.`, "Alterar campos"))) return;
    setErro("");
    const campos = catalogo.flatMap((c) => (modos[c.classe] ? [{ classe: c.classe, modo: modos[c.classe] as Modo }] : []));
    try {
      await api.call(api.client.PUT("/acesso/campos", { body: { sujeito_tipo: tipo, sujeito_id: sujeitoId, campos } }));
      qc.invalidateQueries({ queryKey: chave });
      toast("Campos salvos.");
    } catch (e) {
      setErro(msgErro(e, "Não foi possível salvar os campos."));
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar);
  if (dados.isPending) return <Spinner />;
  if (!dados.data) return <ErroCarregar q={dados} oque="os campos" />;
  const motor = Object.entries(dados.data.modos);
  return (
    <section className="cmp-bloco" aria-label={`Campos de ${dados.data.nome}`} data-testid="cmp-editor">
      <h3>{dados.data.nome}</h3>
      <p className="muted">
        {motor.length > 0 ? <>Módulos com controle novo: {motor.map(([m, v]) => <span key={m} className="ap-chip ap-chip-modo">{m === "*" ? "todos" : m}: {MODO_MOTOR[v] ?? v}</span>)}</> : <>Nenhum módulo usa o controle novo ainda (modo compat): salvar aqui não altera a regra atual.</>}
      </p>
      {catalogo.map((c) => (
        <div className="cmp-linha" key={c.classe} data-testid={`cmp-linha-${c.classe}`}>
          <div className="cmp-nome">
            <b>{c.nome}</b>
            <div><small className="muted">{c.descricao}</small></div>
          </div>
          <Select
            value={modos[c.classe] ?? ""}
            onChange={(e) => setModos((m) => ({ ...m, [c.classe]: e.target.value as Modo | "" }))}
            options={[{ value: "", label: "Herdar" }, ...c.modos.map((m) => ({ value: m, label: MODOS[m as Modo] ?? m }))]}
            aria-label={c.nome}
            data-testid={`cmp-modo-${c.classe}`}
          />
        </div>
      ))}
      {erro && <p role="alert" className="cmp-erro" data-testid="cmp-erro">{erro}</p>}
      <div className="ap-acoes">
        <button className="btn primary" type="button" disabled={ocupado} aria-busy={ocupado} onClick={executar} data-testid="cmp-salvar">Salvar campos</button>
      </div>
      {pergunta.node}
    </section>
  );
}

export function useSujeitosAcesso(tipo: Tipo) {
  // erro-silencioso: quem usa o hook mostra ErroOpcoes com estas consultas (AcessoCampos e AcessoIA)
  const grupos = useQuery({ queryKey: ["grupos"], queryFn: () => api.call(api.client.GET("/grupos-acesso")) });
  // erro-silencioso: idem, ErroOpcoes em quem usa o hook
  const pessoas = useQuery({ queryKey: ["acesso-pessoas"], queryFn: () => api.call(api.client.GET("/acesso/pessoas")), enabled: tipo === "usuario" });
  const opcoes = useMemo(() => {
    if (tipo === "grupo") return (grupos.data ?? []).map((g) => ({ value: g.id, label: `${g.nome}${g.tipo && g.tipo !== "papel" ? ` (${g.tipo === "restricao" ? "restrição" : "complemento"})` : ""}` }));
    if (tipo === "usuario") return (pessoas.data ?? []).map((p) => ({ value: p.id, label: `${p.nome} · ${p.email}` }));
    return [];
  }, [tipo, grupos.data, pessoas.data]);
  return { grupos, pessoas, opcoes };
}
