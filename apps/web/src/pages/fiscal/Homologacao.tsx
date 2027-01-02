import { msgErroSimples } from "../../lib/erro";
import { type Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { dataHoraBR } from "../../lib/format";
import { api, useCan, useMe } from "../../lib/session";
import { lojaDaTela } from "../../lib/loja-da-tela";
import { useReiniciarAoTrocar } from "../../lib/useReiniciarAoTrocar";
import { useModoUI } from "../../shell/modo-ui";
import { useConfirm } from "../../ui/ui";
import { fraseAmbiente } from "./comum";

/** Resultado da pré-checagem (sem emitir nada): pendências da loja e o status dos serviços da SEFAZ. */
export function ResultadoChecagem({ checagem }: { checagem: Schemas["ChecagemHomologacao"] }) {
  return (
    <div className={`note ${checagem.pronto ? "" : "warn"}`} aria-live="polite" data-testid="pre-checagem-homologacao">
      <b>{checagem.pronto ? "Pré-checagem aprovada" : "Falta preparar esta loja"}</b>
      {checagem.simulado && <p>Emissor simulado: nenhuma chamada à SEFAZ e nenhuma validade fiscal.</p>}
      {checagem.pendencias.length > 0 && <ul>{checagem.pendencias.map((p) => <li key={p}>{p}</li>)}</ul>}
      {checagem.servicos.map((p) => <p key={p.nome}>{p.nome}: {p.cstat ?? "—"} · {p.motivo}</p>)}
    </div>
  );
}

/** O roteiro de homologação da loja atual: último resultado, pré-checagem e execução. O mesmo do «Configurar o Nitrous» (ONB-02). */
export function useHomologacao() {
  const loja = useMe().data?.loja_atual.id ?? "";
  const can = useCan();
  const qc = useQueryClient();
  const [checagem, setChecagem] = useState<Schemas["ChecagemHomologacao"] | null>(null);
  const [ocupado, setOcupado] = useState(false);
  const [erro, setErro] = useState("");
  useReiniciarAoTrocar(loja, () => { setChecagem(null); setErro(""); });
  // erro-silencioso: quem usa o hook mostra a falha (`estado.isError`)
  const estado = useQuery({
    queryKey: ["fiscal-homologacao", loja],
    queryFn: () => api.call(api.client.GET("/fiscal/homologacao")),
    enabled: !!loja && can("fiscal.notas.ver"),
    refetchInterval: (q) => ocupado || q.state.data?.ultimo?.status === "executando" ? 1500 : false,
  });
  const permissoes = ["fiscal.notas.ver", "fiscal.notas.criar", "fiscal.notas.emitir", "fiscal.notas.cancelar", "fiscal.auxiliares.criar", "fiscal.compras.importar"];
  const podeRodar = permissoes.every(can);
  const ultimo = estado.data?.ultimo;
  const emCurso = ultimo?.status === "executando";
  const executar = async (rodar: boolean, antes?: () => Promise<boolean>) => {
    setOcupado(true);
    setErro("");
    try {
      if (antes && !(await antes())) return;
      // o certificado e o cadastro conferidos são os da loja desta tela, mesmo que outra aba tenha trocado a sessão
      const c = await api.call(api.client.POST("/fiscal/homologacao/pre-checagem", { params: { query: { loja_id: lojaDaTela()?.id ?? loja } } }));
      setChecagem(c);
      if (rodar && c.pronto) {
        const resultado = await api.call(api.client.POST("/fiscal/homologacao"));
        qc.setQueryData(["fiscal-homologacao", loja], { ultimo: resultado });
        qc.invalidateQueries({ queryKey: ["fiscal-config"] });
      }
    } catch (e) {
      setErro(msgErroSimples(e, "Não foi possível confirmar o resultado. Consulte os passos antes de repetir."));
    } finally {
      await qc.invalidateQueries({ queryKey: ["fiscal-homologacao", loja] });
      setOcupado(false);
    }
  };
  return { can, checagem, ocupado, erro, estado, podeRodar, ultimo, emCurso, executar };
}

export function Homologacao() {
  const { can, checagem, ocupado, erro, estado, podeRodar, ultimo, emCurso, executar } = useHomologacao();
  const celular = useModoUI() === "celular";
  const { confirm, node } = useConfirm();
  if (!can("fiscal.notas.ver")) return null;
  // O roteiro emite e cancela notas na SEFAZ: no celular, pergunta antes e diz o ambiente.
  const rodar = async () => {
    if (celular && !(await confirm("Rodar o roteiro de homologação?", `${fraseAmbiente(2)} São emitidas e canceladas duas notas de R$ 1,00 na SEFAZ, com carta de correção.`, "Rodar roteiro", false, "Cancelar", true))) return;
    await executar(true);
  };
  return (
    <section className="fsec" data-testid="cartao-homologacao">
      <header>
        <h2>Homologação</h2>
        <p>Teste a comunicação fiscal desta loja da Bahia. NF-e e NFC-e precisam estar em Homologação.</p>
      </header>
      <p>O roteiro emite e cancela duas notas de R$ 1,00, envia uma carta de correção e consulta a distribuição de DF-e. Pode usar a série real da loja: os números de Homologação são separados dos de Produção.</p>
      <p className="muted">As notas ficam marcadas como teste, sem movimentar estoque ou financeiro. O roteiro é interrompido no primeiro erro. Uma nota autorizada antes da falha pode precisar de cancelamento na tela de notas.</p>
      {!podeRodar && <p className="note warn">Solicite ao administrador as permissões de criar, ver, emitir e cancelar notas, criar cadastros em Impostos e certificado e importar notas de compras.</p>}
      {checagem && <ResultadoChecagem checagem={checagem} />}
      {(erro || estado.isError) && <p role="alert" className="note warn">{erro || "Não foi possível carregar o último roteiro."}</p>}
      <div className="addrow">
        <button className="btn" onClick={() => executar(false)} disabled={ocupado || emCurso}>Verificar pré-checagem</button>
        <button className="btn primary" onClick={() => void rodar()} disabled={!podeRodar || ocupado || emCurso} data-testid="rodar-homologacao">
          {ocupado || emCurso ? "Executando roteiro…" : "Rodar roteiro de homologação"}
        </button>
      </div>
      {ultimo && (
        <div style={{ marginTop: 16 }} aria-live="polite" data-testid="resultado-homologacao">
          <b>{ultimo.status === "concluido" ? "Roteiro concluído" : ultimo.status === "erro" ? "Roteiro interrompido no primeiro erro" : "Roteiro em execução"}</b>
          <p className="muted">{dataHoraBR(ultimo.inicio)} · {ultimo.simulado ? "Simulação sem valor fiscal" : "Ambiente de homologação SEFAZ"}</p>
          <ol>
            {ultimo.passos.map((p, i) => (
              <li key={i} style={{ marginBottom: 12 }}>
                <b>{p.nome}</b> · {p.status === "concluido" ? "Concluído" : p.status === "erro" ? "Erro" : p.status === "executando" ? "Executando…" : "Aguardando"}
                {p.numero > 0 && <span> · nº {p.numero}</span>}
                {p.hora && <small style={{ display: "block" }}>{dataHoraBR(p.hora)}</small>}
                {p.motivo && <div>{p.cstat ? `cStat ${p.cstat} · ` : ""}{p.motivo}</div>}
                {p.protocolo && <small style={{ display: "block" }}>Protocolo: {p.protocolo}</small>}
              </li>
            ))}
          </ol>
        </div>
      )}
      {node}
    </section>
  );
}
