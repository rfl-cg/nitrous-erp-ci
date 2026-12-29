import type { Schemas } from "@nitrous/api-client";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { api } from "../lib/session";
import { ErroCarregar, ErroOpcoes } from "../ui/ErroCarregar";
import { Field, Input, Select, Spinner } from "../ui/ui";
import { useAcoesAcesso } from "./useAcoesAcesso";
import "./GrupoMatriz.css";
import "./AcessoPolitica.css";

// «O que esta pessoa pode fazer, e por quê» (PERM-29, docs/modulos/permissoes-v2.md §22): a matriz de capacidades de outra pessoa
// (config.grupos, na aba «Pessoas») e a da própria (em Segurança). A explicação é a do mesmo motor da API: o simulador para outra pessoa e
// «/eu/acesso/explicar» para si. Só leitura.

export const MODO: Record<string, string> = { compat: "Compat", sombra: "Sombra", ativo: "Ativo" };
const ORIGEM_TEXTO: Record<string, string> = {
  "permissao.concedida": "Concedida",
  "permissao.ausente": "Nenhum grupo concede",
  "permissao.negada": "Negada",
  "permissao.negada_restricao": "Negada por restrição",
  "permissao.negada_grupo": "Negada por grupo",
  "permissao.ajuste_liga": "Ativada por ajuste",
  "permissao.ajuste_desliga": "Desativada por ajuste",
};

type Linha = Schemas["AcessoLinhaEfetiva"];
type Explicacao = Schemas["SimuladorResultado"] & { dica?: string };

const regraNova = (l: Linha) => `${ORIGEM_TEXTO[l.codigo] ?? l.codigo}${l.origem?.nome ? ` · ${l.origem.nome}` : ""}${l.ajuste ? ` · ajuste: ${l.ajuste}` : ""}`;
// Fora do modo ativo quem decide é o grupo principal: a origem calculada pelas camadas novas não é a de hoje e não pode parecer que é.
// A própria pessoa só vê a de hoje; quem administra vê as duas, cada uma com o seu nome.
const origemDe = (l: Linha, detalhada?: boolean) => {
  if (l.modo === "ativo") return regraNova(l);
  const hoje = l.compat ? "Vem do grupo principal" : "O grupo principal não concede esta ação";
  return detalhada ? `Hoje: ${hoje.toLowerCase()}. Nas regras novas: ${regraNova(l)}` : hoje;
};
const casa = (l: Linha, filtro: string) => !filtro || `${l.nome} ${l.chave} ${l.modulo}`.toLowerCase().includes(filtro.toLowerCase());

/** O texto da decisão e as condições de horário e rede (também usado pela aba «Simulador»). */
export function MotivosDaDecisao({ texto, condicoes }: Pick<Explicacao, "texto" | "condicoes">) {
  return (
    <>
      <p>{texto}</p>
      {condicoes.map((c, i) => (
        <p key={i} className={c.atende ? "muted" : "pol-aviso"}>{c.detalhe}</p>
      ))}
    </>
  );
}

/** `pessoa` é a chave do cache (o id de outra pessoa ou «eu»); `explicar` é a consulta que sabe dizer o porquê. */
type Explicador = { pessoa: string; explicar: (acao: string) => Promise<Explicacao>; nota?: string };

function Resposta({ acao, pessoa, explicar, nota }: Explicador & { acao: string }) {
  const q = useQuery({ queryKey: ["acesso-explicar", pessoa, acao], queryFn: () => explicar(acao) });
  if (q.isPending) return <Spinner />;
  if (!q.data) return <ErroCarregar q={q} oque="a explicação" />;
  const r = q.data;
  return (
    <div className="ap-explicacao" role="status" data-testid={`ap-porque-${acao}`}>
      <p>
        <span className={`ap-chip ${r.permitido ? "ok" : "no"}`}>{r.permitido ? "Permitido" : "Negado"}</span>
      </p>
      <MotivosDaDecisao
        // o texto do servidor fala em modos e camadas: para a própria pessoa, fora do modo ativo, basta de onde vem hoje
        texto={pessoa === "eu" && r.modo !== "ativo" ? (r.em_vigor ? "O seu grupo principal concede esta ação." : "O seu grupo principal não concede esta ação.") : r.texto}
        condicoes={r.condicoes}
      />
      {r.dica && <p className="muted">{r.dica}</p>}
      {nota && <p className="muted">{nota}</p>}
    </div>
  );
}

function LinhaCapacidade({ l, detalhada, ...explicador }: Explicador & { l: Linha; detalhada?: boolean }) {
  const [aberta, setAberta] = useState(false);
  return (
    <div className="ap-efetiva-linha" data-testid={`ap-efetivo-${l.chave}`}>
      <div className="ap-efetiva-nome">
        <b>{l.nome}</b> <small className="muted mono">{l.chave}</small>
        <div><small className="muted">{origemDe(l, detalhada)}</small></div>
      </div>
      <div className="ap-chips">
        {detalhada && (
          <>
            <span className={`ap-chip ${l.em_vigor ? "ok" : "no"}`} data-testid={`ap-efetivo-${l.chave}-vigor`}>{l.em_vigor ? "Válida" : "Inválida"}</span>
            <span className="ap-chip">hoje: {l.compat ? "sim" : "não"}</span>
            <span className="ap-chip">novo: {l.novo ? "sim" : "não"}</span>
            <span className="ap-chip">{MODO[l.modo] ?? l.modo}</span>
          </>
        )}
        <button className="btn" type="button" aria-expanded={aberta} aria-label={`Por quê: ${l.modulo} · ${l.nome}`} onClick={() => setAberta((v) => !v)} data-testid={`ap-efetivo-${l.chave}-porque`}>Por quê?</button>
      </div>
      {aberta && <Resposta acao={l.chave} {...explicador} />}
    </div>
  );
}

const explicarOutra = (id: string) => (acao: string) => api.call(api.client.POST("/acesso/simular", { body: { sujeito: { usuario_id: id }, acao, contexto: {} } }));
const NOTA_CONTEXTO = "Horário e rede são conferidos agora, com o seu endereço. Para outro momento ou endereço, use a aba «Simulador».";

/** Matriz completa de outra pessoa (dentro do modal de acesso, em «Pessoas»). */
export function CapacidadesPessoa({ id }: { id: string }) {
  const efetivo = useQuery({ queryKey: ["acesso-efetivo", id], queryFn: () => api.call(api.client.GET("/acesso/pessoas/{id}/capacidades", { params: { path: { id } } })) });
  const [filtro, setFiltro] = useState("");
  const [soDiferencas, setSoDiferencas] = useState(false);
  const linhas = (efetivo.data?.linhas ?? []).filter((l) => casa(l, filtro) && (!soDiferencas || l.compat !== l.em_vigor || !!l.ajuste || l.codigo.includes("negada")));
  return (
    <section className="ap-bloco" aria-label="Permissões desta pessoa e respectivas origens" data-testid="ap-efetivo">
      <h3>Permissões desta pessoa e respectivas origens</h3>
      <p className="muted">Cada ação com o que o grupo principal concede, o resultado das novas camadas e a situação atual, com a origem da decisão. «Por quê?» explica a decisão.</p>
      <Field label="Filtrar ações">
        <Input value={filtro} onChange={(e) => setFiltro(e.target.value)} placeholder="Ex.: excluir, vendas" data-testid="ap-efetivo-busca" />
      </Field>
      <label className="ck"><input type="checkbox" checked={soDiferencas} onChange={(e) => setSoDiferencas(e.target.checked)} data-testid="ap-efetivo-diferencas" /> Somente o alterado ou negado</label>
      {efetivo.isPending ? <Spinner /> : <ErroOpcoes q={efetivo} oque="a visão efetiva" />}
      {linhas.slice(0, 400).map((l) => (
        <LinhaCapacidade key={l.chave} l={l} detalhada pessoa={id} explicar={explicarOutra(id)} nota={NOTA_CONTEXTO} />
      ))}
      {linhas.length > 400 && <p className="muted">Exibindo 400 de {linhas.length} ações. Use o filtro para localizar as demais.</p>}
    </section>
  );
}

const explicarMinha = (acao: string) => api.call(api.client.GET("/eu/acesso/explicar", { params: { query: { acao } } }));

/** «O que eu posso fazer, e por quê»: qualquer pessoa, sobre si. */
export function MeuAcesso() {
  const meu = useQuery({ queryKey: ["meu-acesso"], queryFn: () => api.call(api.client.GET("/eu/acesso")) });
  const { catalogo, acoes } = useAcoesAcesso();
  const [filtro, setFiltro] = useState("");
  const [acao, setAcao] = useState("");
  const porModulo = new Map<string, Linha[]>();
  for (const l of meu.data?.acoes ?? []) {
    if (!casa(l, filtro)) continue;
    const grupo = porModulo.get(l.modulo);
    if (grupo) grupo.push(l);
    else porModulo.set(l.modulo, [l]);
  }
  return (
    <section className="seg-card reveal ap-bloco" aria-label="Suas permissões e respectivas origens" data-testid="meu-acesso">
      <h3>Suas permissões e respectivas origens</h3>
      <p className="muted seg-intro">As ações disponíveis para você hoje, com a origem de cada uma.</p>
      {meu.isPending && <Spinner />}
      {meu.error && <ErroCarregar q={meu} oque="o seu acesso" />}
      {meu.data && (
        <>
          <Field label="Procurar no que posso fazer">
            <Input value={filtro} onChange={(e) => setFiltro(e.target.value)} placeholder="Ex.: excluir, vendas" data-testid="meu-acesso-busca" />
          </Field>
          {porModulo.size === 0 && <p className="muted">Nenhuma ação encontrada.</p>}
          {[...porModulo].map(([modulo, linhas]) => (
            // com filtro, o módulo já vem aberto (o `key` remonta o <details> quando a busca começa ou termina)
            <details className="matriz-modulo" key={`${modulo}-${filtro ? 1 : 0}`} open={!!filtro} data-testid="meu-acesso-modulo">
              <summary>
                <b>{modulo}</b> <span className="ap-chip">{linhas.length}</span>
              </summary>
              {linhas.map((l) => (
                <LinhaCapacidade key={l.chave} l={l} pessoa="eu" explicar={explicarMinha} />
              ))}
            </details>
          ))}
        </>
      )}
      <Field label="Não consegue executar uma ação? Selecione a ação">
        <Select value={acao} placeholder="Selecione a ação" onChange={(e) => setAcao(e.target.value)} options={acoes} data-testid="meu-acesso-acao" />
      </Field>
      <ErroOpcoes q={catalogo} oque="as ações" />
      {acao && <Resposta acao={acao} pessoa="eu" explicar={explicarMinha} />}
    </section>
  );
}
