// IA-ESFORCO-62: quanto o modelo pensa antes de responder no chat (tela aprovada pelo Rafael em 25/12/2026). Vale para a empresa toda.
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import type { Schemas } from "@nitrous/api-client";
import { api } from "../lib/session";
import { Aviso } from "../ui/DuasEtapasPartes";
import { useToast } from "../ui/ui";
import { radiosTeclado } from "../ui/useAbasTeclado";
import "./esforco.css";

type Config = Schemas["IAConfig"];
type Nivel = NonNullable<Config["esforco"]>;

const NIVEIS: { valor: Nivel; nome: string; texto: string }[] = [
  { valor: "padrao", nome: "Padrão", texto: "Responde diretamente, sem raciocínio prévio." },
  { valor: "rapido", nome: "Rápido", texto: "Resposta imediata, sem raciocínio prévio. Indicado para consultas simples, como preço e estoque. É o de menor consumo." },
  { valor: "baixo", nome: "Baixo", texto: "Raciocínio curto. Indicado para o dia a dia." },
  { valor: "alto", nome: "Alto", texto: "Raciocínio aprofundado. Indicado para comparar períodos e analisar vendas. Demora e consome mais." },
  { valor: "maximo", nome: "Máximo", texto: "Raciocínio máximo. Para perguntas difíceis. É o mais demorado e o de maior consumo." },
];

export default function EsforcoIA({ config }: { config: Config }) {
  const toast = useToast();
  const qc = useQueryClient();
  const [erro, setErro] = useState("");
  const salvar = useMutation({
    mutationFn: (esforco: Nivel) => {
      const { modelo_ia: _, ...atual } = config; // só leitura: não volta ao servidor
      return api.call(api.client.PUT("/ia/config", { body: { ...atual, esforco } }));
    },
    onSuccess: (c, nivel) => {
      qc.setQueryData(["ia-config"], c);
      void qc.invalidateQueries({ queryKey: ["ia-uso"] }); // o chat lê daqui se vai mostrar «Pensando…»
      setErro("");
      toast(`Esforço da IA: ${NIVEIS.find((n) => n.valor === nivel)?.nome}. Aplica-se a partir da próxima pergunta.`);
    },
    onError: (e) => setErro(e instanceof Error && e.message ? e.message : "Não foi possível salvar."),
  });
  const modelo = config.modelo_ia;
  const aceitos: readonly string[] = modelo?.aceitos ?? ["padrao"];
  const gravado = (salvar.isPending ? salvar.variables : config.esforco) ?? "padrao";
  const marcado = aceitos.includes(gravado) ? gravado : "padrao";
  const posicao = NIVEIS.findIndex((n) => n.valor === marcado);
  return (
    <div className="ia-esforco" data-testid="ia-esforco">
      <b id="ia-esforco-titulo">Esforço da IA</b>
      <p>Nível de raciocínio do Assistente antes de responder no chat. Aplica-se a toda a empresa, a partir da próxima pergunta.</p>
      {/* a escolha grava na hora: a seta só leva o foco, Enter ou Espaço escolhem */}
      <div className="seg niveis" role="radiogroup" aria-labelledby="ia-esforco-titulo" aria-busy={salvar.isPending} {...radiosTeclado(true)}>
        <span className="fundo" aria-hidden="true" style={{ transform: `translateX(${posicao * 100}%)` }} />
        {NIVEIS.map((n) => (
          <button key={n.valor} type="button" role="radio" aria-checked={n.valor === marcado} disabled={!aceitos.includes(n.valor)}
            aria-describedby={aceitos.includes(n.valor) ? undefined : "ia-esforco-explica"}
            onClick={() => { if (n.valor !== marcado && !salvar.isPending) salvar.mutate(n.valor); }}>{n.nome}</button>
        ))}
      </div>
      <p className="explica" id="ia-esforco-explica" aria-live="polite" data-testid="ia-esforco-explica">{aceitos.length < NIVEIS.length ? modelo?.motivo : NIVEIS[posicao].texto}</p>
      {modelo?.modelo && <p className="modelo" data-testid="ia-esforco-modelo">Modelo em uso: <span translate="no">{modelo.modelo}</span></p>}
      {erro && <Aviso tipo="dan">{erro}</Aviso>}
    </div>
  );
}
