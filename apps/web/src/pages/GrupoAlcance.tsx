import type { Schemas } from "@nitrous/api-client";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";
import { api } from "../lib/session";
import { ErroOpcoes } from "../ui/ErroCarregar";
import "./GrupoAlcance.css";

// Coluna «Alcance» do editor de grupos (PERM-06, docs/modulos/permissoes-v2.md §9; design/permissoes-v2-preview.html): para cada domínio de
// registro, quais registros a pessoa do grupo vê e mexe. «Padrão» não grava regra: vale o que a tela já fazia (regra 11). Os nomes
// da tela são Meus · Equipe · Loja · Todos; no servidor, proprio · equipe · loja · empresa.

const ROTULO_NIVEL: Record<string, string> = { proprio: "Meus", equipe: "Equipe", loja: "Loja", empresa: "Todos" };
const chave = (dominio: string, operacao: string) => `${dominio}/${operacao}`;

type Escolhas = Record<string, string>; // "dominio/operacao" -> nível ("" = padrão)

function deRegras(regras: Schemas["EscopoRegra"][] | undefined): Escolhas {
  const out: Escolhas = {};
  for (const r of regras ?? []) out[chave(r.dominio, r.operacao)] = r.nivel;
  return out;
}

const igual = (a: Escolhas, b: Escolhas) => {
  const ks = new Set([...Object.keys(a), ...Object.keys(b)]);
  for (const k of ks) if ((a[k] ?? "") !== (b[k] ?? "")) return false;
  return true;
};

/** Estado do alcance do grupo em edição: carrega o catálogo e as regras, guarda as escolhas e grava com `salvar(grupoId)`. */
export function useAlcanceGrupo(aberto: boolean, grupoId?: string) {
  // erro-silencioso: o erro das duas consultas aparece na seção «Alcance dos registros» (AlcanceDoGrupo, com ErroOpcoes)
  const catalogo = useQuery({ queryKey: ["escopos-catalogo"], enabled: aberto, queryFn: () => api.call(api.client.GET("/acesso/escopos")) });
  // erro-silencioso: o mesmo aviso da seção, logo abaixo do catálogo
  const regras = useQuery({
    queryKey: ["escopos-grupo", grupoId],
    enabled: aberto && !!grupoId,
    queryFn: () => api.call(api.client.GET("/grupos-acesso/{id}/escopos", { params: { path: { id: grupoId! } } })),
  });
  const [escolhas, setEscolhas] = useState<Escolhas>({});
  const [original, setOriginal] = useState<Escolhas>({});
  useEffect(() => {
    if (!aberto) return;
    const base = grupoId ? deRegras(regras.data?.regras) : {};
    setEscolhas(base);
    setOriginal(base);
  }, [aberto, grupoId, regras.data]);
  const sujo = useMemo(() => !igual(escolhas, original), [escolhas, original]);
  const escolher = (dominio: string, operacao: string, nivel: string) => setEscolhas((e) => ({ ...e, [chave(dominio, operacao)]: nivel }));
  // acao-sem-aviso:ok quem chama (salvar do modal de grupos, Configuracoes.tsx) trata a recusa e avisa com toast
  const salvar = async (id: string) => {
    const corpo = Object.entries(escolhas)
      .filter(([, nivel]) => nivel !== "")
      .map(([k, nivel]) => {
        const [dominio, operacao] = k.split("/");
        return { dominio, operacao: operacao as "ver" | "editar", nivel: nivel as Schemas["EscopoRegra"]["nivel"] };
      });
    await api.call(api.client.PUT("/grupos-acesso/{id}/escopos", { params: { path: { id } }, body: { regras: corpo } }));
    setOriginal(escolhas);
  };
  return { catalogo, regras, escolhas, escolher, sujo, salvar, carregando: aberto && !!grupoId && regras.isPending };
}

export type AlcanceGrupo = ReturnType<typeof useAlcanceGrupo>;

function Escolha({ dominio, operacao, rotulo, niveis, valor, aoEscolher }: { dominio: string; operacao: string; rotulo: string; niveis: string[]; valor: string; aoEscolher: (n: string) => void }) {
  const opcoes = [{ v: "", t: "Padrão" }, ...niveis.map((n) => ({ v: n, t: ROTULO_NIVEL[n] ?? n }))];
  return (
    <div className="alc" role="group" aria-label={`Alcance: ${rotulo}`} data-testid={`alcance-${dominio}-${operacao}`}>
      {opcoes.map((o) => (
        <button key={o.v || "padrao"} type="button" aria-pressed={valor === o.v} className={o.v === "" ? "alc-padrao" : undefined} data-testid={`alcance-${dominio}-${operacao}-${o.v || "padrao"}`} onClick={() => aoEscolher(o.v)}>
          {o.t}
        </button>
      ))}
    </div>
  );
}

/** A seção «Alcance dos registros» do editor de grupos. */
export function AlcanceDoGrupo({ a }: { a: AlcanceGrupo }) {
  const dominios = a.catalogo.data ?? [];
  const areas = [...new Set(dominios.map((d) => d.area))];
  return (
    <section className="perm-alcance" aria-label="Alcance dos registros" data-testid="grupo-alcance">
      <h3>Alcance dos registros</h3>
      <p className="muted">
        Registros que as pessoas deste grupo consultam e alteram: apenas os <b>Meus</b>, os da <b>Equipe</b>, os da <b>Loja</b> ou <b>Todos</b> da empresa. <b>Padrão</b> não altera nada: mantém-se o comportamento atual do sistema. O alcance passa a ser aplicado quando a empresa ativa o controle no módulo.
      </p>
      <ErroOpcoes q={a.catalogo} oque="os domínios de alcance" />
      <ErroOpcoes q={a.regras} oque="as regras de alcance do grupo" />
      {a.carregando && <p className="muted">Carregando o alcance do grupo…</p>}
      {areas.map((area) => (
        <div key={area} className="alc-area">
          <h4>{area}</h4>
          {dominios
            .filter((d) => d.area === area)
            .map((d) => (
              <div key={d.dominio} className="alc-linha" data-testid={`alcance-linha-${d.dominio}`}>
                <div className="alc-nome">
                  <b>{d.rotulo}</b>
                  <small className="muted">{d.texto}</small>
                </div>
                <div className="alc-ops">
                  {d.operacoes.map((o) => (
                    <div key={o.operacao} className="alc-op">
                      <span className="alc-rot">{o.rotulo}</span>
                      <Escolha dominio={d.dominio} operacao={o.operacao} rotulo={`${d.rotulo}, ${o.rotulo.toLowerCase()}`} niveis={d.niveis} valor={a.escolhas[chave(d.dominio, o.operacao)] ?? ""} aoEscolher={(n) => a.escolher(d.dominio, o.operacao, n)} />
                    </div>
                  ))}
                </div>
              </div>
            ))}
        </div>
      ))}
    </section>
  );
}
