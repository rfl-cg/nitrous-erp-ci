import type { Schemas } from "@nitrous/api-client";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { msgErro } from "../lib/erro";
import { api } from "../lib/session";
import { ErroOpcoes } from "../ui/ErroCarregar";
import { CorpoDaLista } from "../ui/CorpoDaLista";
import { Field, Input, Select, Switch, useToast } from "../ui/ui";
import { useAcoesAcesso } from "./useAcoesAcesso";
import { useAcaoUnica } from "../ui/useAcaoUnica";
import "./GrupoMatriz.css";
import "./AcessoPolitica.css";

// Aba «Simulador» dos grupos de acesso (PERM-29, docs/modulos/permissoes-v2.md §22): «a pessoa X poderia fazer Y?» e «o que muda entre A e B?»,
// com o mesmo motor da API e da publicação. Nada é gravado, aprovado ou consumido; mostra a estrutura do acesso, nunca os dados da pessoa.

export function AcessoSimulador() {
  const toast = useToast();
  const pessoas = useQuery({ queryKey: ["acesso-pessoas"], queryFn: () => api.call(api.client.GET("/acesso/pessoas")) });
  const { catalogo, acoes } = useAcoesAcesso();
  const [a, setA] = useState("");
  const [b, setB] = useState("");
  const [acao, setAcao] = useState("");
  const [rascunho, setRascunho] = useState(false);
  const [origem, setOrigem] = useState("web");
  const [ip, setIp] = useState("");
  const [res, setRes] = useState<Schemas["SimuladorResultado"] | null>(null);
  const [cmp, setCmp] = useState<Schemas["SimuladorComparacao"] | null>(null);
  const opcoesPessoa = (pessoas.data ?? []).map((p) => ({ value: p.id, label: `${p.nome} · ${p.grupo}` }));

  const simular = async () => {
    if (!a || !acao) return toast("Escolha a pessoa e a ação.", "erro");
    try {
      setCmp(null);
      setRes(await api.call(api.client.POST("/acesso/simular", { body: { sujeito: { usuario_id: a, rascunho_politica: rascunho || undefined }, acao, contexto: { ip: ip.trim() || undefined, canal: origem === "mcp" ? "mcp" : "web", app: origem === "campo" ? "campo" : "web" } } })));
    } catch (e) {
      toast(msgErro(e, "Não foi possível simular."), "erro");
    }
  };
  const comparar = async () => {
    if (!a) return toast("Escolha a pessoa A.", "erro");
    if (!b && !rascunho) return toast("Escolha a pessoa B ou marque «com o meu rascunho».", "erro");
    try {
      setRes(null);
      const outro = b ? { usuario_id: b } : { usuario_id: a, rascunho_politica: true };
      setCmp(await api.call(api.client.POST("/acesso/comparar", { body: { a: { usuario_id: a }, b: outro } })));
    } catch (e) {
      toast(msgErro(e, "Não foi possível comparar."), "erro");
    }
  };
  const sim = useAcaoUnica(simular);
  const comp = useAcaoUnica(comparar);
  const nomeAcao = (k: string) => acoes.find((o) => o.value === k)?.label ?? k;
  return (
    <div className="acesso-politica" data-testid="acesso-simulador">
      <p className="muted">
        Veja o que uma pessoa poderia fazer, e por quê, sem mexer em nada: nenhuma aprovação, limite ou aviso é criado. Marque «com o meu rascunho» para ver como ficaria depois de publicar.
      </p>
      <CorpoDaLista q={pessoas} oque="as pessoas">
        <div className="pol-cartao">
          <Field label="Pessoa">
            <Select options={opcoesPessoa} placeholder="Escolha a pessoa" value={a} onChange={(e) => setA(e.target.value)} data-testid="sim-pessoa" />
          </Field>
          <Field label="Ação">
            <Select options={acoes} placeholder="Escolha a ação" value={acao} onChange={(e) => setAcao(e.target.value)} data-testid="sim-acao" />
          </Field>
          <ErroOpcoes q={catalogo} oque="as ações" />
          <Field label="Origem do acesso">
            <Select value={origem} onChange={(e) => setOrigem(e.target.value)} options={[{ value: "web", label: "Sistema completo" }, { value: "campo", label: "Modo vendedor" }, { value: "mcp", label: "Agente MCP" }]} />
          </Field>
          <Field label="IP de origem (opcional)">
            <Input value={ip} maxLength={64} onChange={(e) => setIp(e.target.value)} placeholder="Ex.: 200.10.10.5" data-testid="sim-ip" />
          </Field>
          <div className="pol-opcao">
            <Switch checked={rascunho} onChange={setRascunho} label="Com o meu rascunho de política" />
          </div>
          <div className="ap-acoes">
            <button className="btn primary" type="button" disabled={sim.ocupado} aria-busy={sim.ocupado} onClick={sim.executar} data-testid="sim-simular">Simular</button>
          </div>
        </div>
        <div className="pol-cartao">
          <Field label="Comparar com a pessoa (B)">
            <Select options={opcoesPessoa} placeholder="Sem comparação" value={b} onChange={(e) => setB(e.target.value)} data-testid="sim-pessoa-b" />
          </Field>
          <div className="ap-acoes">
            <button className="btn" type="button" disabled={comp.ocupado} aria-busy={comp.ocupado} onClick={comp.executar} data-testid="sim-comparar">Comparar</button>
          </div>
        </div>
      </CorpoDaLista>
      {res && (
        <section className="pol-cartao" aria-live="polite" data-testid="sim-resultado">
          <div className="pol-versao-topo">
            <h3>{res.pessoa || "Pessoa"}</h3>
            <span className="ap-chip" data-testid="sim-veredito">{res.permitido ? "Permitido" : "Negado"}</span>
            <span className="muted">módulo em modo {res.modo}</span>
          </div>
          <p>{res.texto}</p>
          {res.condicoes.map((c) => (
            <p key={c.regra} className={c.atende ? "muted" : "pol-aviso"}>{c.detalhe}</p>
          ))}
        </section>
      )}
      {cmp && (
        <section className="pol-cartao" aria-live="polite" data-testid="sim-comparacao">
          <h3>{cmp.iguais ? "Sem diferença" : `${cmp.pessoa_b || "B"} em relação a ${cmp.pessoa_a || "A"}`}</h3>
          {cmp.ganha.length > 0 && (
            <div><h4>Ganha</h4><ul className="pol-linhas">{cmp.ganha.map((k) => <li key={k}>{nomeAcao(k)}</li>)}</ul></div>
          )}
          {cmp.perde.length > 0 && (
            <div><h4>Perde</h4><ul className="pol-linhas">{cmp.perde.map((k) => <li key={k}>{nomeAcao(k)}</li>)}</ul></div>
          )}
        </section>
      )}
    </div>
  );
}
