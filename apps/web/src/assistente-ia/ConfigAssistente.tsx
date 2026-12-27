// WA-02: «Assistente › Configurações». Hoje guarda a chave da empresa para o time conversar com o Assistente pelo WhatsApp
// (desligada por padrão). Quem tem config.ia liga e desliga; cada pessoa ainda precisa aceitar em «Celular e códigos» (Minha conta).
import { WhatsappLogo } from "@phosphor-icons/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api } from "../lib/session";
import { Aviso } from "../ui/DuasEtapasPartes";
import { Modal, Spinner, Switch, useToast } from "../ui/ui";
import { useBaixarArquivo } from "../ui/useBaixarArquivo";
import EsforcoIA from "./EsforcoIA";

const KEY = ["ia-config"] as const;
const KEY_RECURSOS = ["ia-recursos"] as const;

/** Recursos novos do Assistente (IA-V2): nascem desligados; cada um acrescenta o seu texto aqui quando fica pronto. */
const RECURSOS: Record<string, { titulo: string; texto: string }> = {
  sob_demanda: { titulo: "Ferramentas sob demanda", texto: "Envia apenas um conjunto curto de consultas relacionadas à tela atual e busca as demais sob demanda, respeitando o perfil de IA. Reduz o gasto de tokens por pergunta." },
  memoria: { titulo: "Memória de preferências", texto: "O Assistente pode propor salvar uma preferência de quem conversa («sempre por loja»); a pessoa confirma com um toque, consulta e exclui em Minha conta. Cada pessoa só tem a própria memória." },
  resumo: { titulo: "Memória da conversa com resumo", texto: "Em conversas longas, o início é resumido (sem dados pessoais) e apenas as últimas mensagens seguem na íntegra. O resumo usa a mesma cota diária de consulta." },
  sugestoes: { titulo: "Sugestões de próxima pergunta", texto: "Depois de cada resposta, até três perguntas curtas são sugeridas para envio com um toque. São geradas na mesma chamada da resposta, sem gasto extra de consulta." },
  fontes: { titulo: "Respostas com fonte", texto: "Quando a resposta fala de um cliente, produto, venda, orçamento ou conta, aparece um botão que abre o registro. O sistema confere cada um antes de mostrar." },
  joinha: { titulo: "Avaliar as respostas", texto: "Cada resposta ganha «ajudou» e «não ajudou», com o motivo opcional. Aqui você vê o total dos últimos 30 dias por consulta e exporta os votos (sem o texto das conversas)." },
  stream: { titulo: "Resposta em tempo real", texto: "O texto aparece enquanto o Assistente escreve, mostra o que ele está consultando e permite parar a resposta no meio." },
  enxuto: { titulo: "Resultados enxutos", texto: "Listas longas voltam ao Assistente com o total, as primeiras linhas e quantas não foram incluídas, o que consome menos do teto diário." },
};

export default function ConfigAssistente({ open, onClose }: { open: boolean; onClose: () => void }) {
  const toast = useToast();
  const qc = useQueryClient();
  const [erro, setErro] = useState("");
  const config = useQuery({ queryKey: KEY, queryFn: () => api.call(api.client.GET("/ia/config")), enabled: open, staleTime: 0 });
  const salvar = useMutation({
    mutationFn: (ligado: boolean) => {
      const atual = config.data; // o interruptor só aparece com a configuração carregada (`c` abaixo)
      if (!atual) throw new Error("As configurações ainda não foram carregadas.");
      const { modelo_ia: _, ...resto } = atual; // só leitura: não volta ao servidor
      return api.call(api.client.PUT("/ia/config", { body: { ...resto, whatsapp_ligado: ligado } }));
    },
    onSuccess: (c) => {
      qc.setQueryData(KEY, c);
      setErro("");
      toast(c.whatsapp_ligado ? "Assistente pelo WhatsApp liberado" : "Assistente pelo WhatsApp desativado");
    },
    onError: (e) => setErro(e instanceof Error && e.message ? e.message : "Não foi possível salvar."),
  });
  // erro-silencioso: sem a lista, os recursos novos ficam desligados na tela e o resto das configurações segue funcionando
  const recursos = useQuery({ queryKey: KEY_RECURSOS, queryFn: () => api.call(api.client.GET("/ia/recursos")), enabled: open, staleTime: 0 });
  const trocarRecurso = useMutation({
    mutationFn: ({ nome, ligado }: { nome: string; ligado: boolean }) => {
      const atuais = recursos.data?.ligados ?? [];
      return api.call(api.client.PUT("/ia/recursos", { body: { ligados: ligado ? [...atuais.filter((r) => r !== nome), nome] : atuais.filter((r) => r !== nome) } }));
    },
    onSuccess: (r) => {
      qc.setQueryData(KEY_RECURSOS, r);
      void qc.invalidateQueries({ queryKey: ["ia-uso"] });
      setErro("");
      toast("Recursos do Assistente atualizados");
    },
    onError: (e) => setErro(e instanceof Error && e.message ? e.message : "Não foi possível salvar."),
  });
  const joinhaLigado = !!recursos.data?.ligados.includes("joinha");
  const resumo = useQuery({ queryKey: ["ia-joinha-resumo"], queryFn: () => api.call(api.client.GET("/ia/joinha/resumo")), enabled: open && joinhaLigado, staleTime: 0 });
  const { baixar, baixando } = useBaixarArquivo();
  const c = config.data;
  const lista = (recursos.data?.disponiveis ?? []).filter((n) => RECURSOS[n]);
  return (
    <Modal open={open} onClose={onClose} title="Configurações do Assistente" footer={<button className="btn" onClick={onClose}>Fechar</button>}>
      <div style={{ display: "grid", gap: 14 }} data-testid="ia-config">
        {config.isPending ? <Spinner /> : config.error || !c ? <p role="alert">Não foi possível carregar as configurações.</p> : (
          <>
            <EsforcoIA config={c} />
            <div className="dfa-status">
              <span className="wi"><WhatsappLogo className="ic lg" /></span>
              <div style={{ flex: 1 }}>
                <b>Assistente pelo WhatsApp</b>
                <p>Permite que a equipe para consultar estoque, preços, pedidos e saldos em aberto, e solicitar ações, pelo número de WhatsApp do Nitrous. Usa as permissões de cada pessoa e o mesmo teto diário de IA da empresa. As ações só são executadas depois que a pessoa responde SIM.</p>
              </div>
              <Switch checked={!!c.whatsapp_ligado} label="Permitir o Assistente pelo WhatsApp" onChange={(v) => salvar.mutate(v)} />
            </div>
            {lista.length > 0 && (
              <div style={{ display: "grid", gap: 10 }} data-testid="ia-recursos">
                <b>Recursos novos</b>
                {lista.map((nome) => (
                  <div key={nome} className="dfa-status" data-testid={`ia-recurso-${nome}`}>
                    <div style={{ flex: 1 }}>
                      <b>{RECURSOS[nome].titulo}</b>
                      <p>{RECURSOS[nome].texto}</p>
                    </div>
                    <Switch checked={!!recursos.data?.ligados.includes(nome)} label={RECURSOS[nome].titulo} onChange={(v) => trocarRecurso.mutate({ nome, ligado: v })} />
                  </div>
                ))}
              </div>
            )}
            {joinhaLigado && (
              <div style={{ display: "grid", gap: 8 }} data-testid="ia-joinha-resumo">
                <b>Avaliações das respostas (30 dias)</b>
                {resumo.isPending ? <Spinner /> : resumo.error || !resumo.data ? <p role="alert">Não foi possível carregar as avaliações.</p> : (
                  <>
                    <p data-testid="ia-joinha-totais">{resumo.data.positivos} avaliações positivas · {resumo.data.negativos} avaliações negativas</p>
                    {resumo.data.por_ferramenta.length > 0 && (
                      <ul style={{ margin: 0, paddingLeft: 18 }}>
                        {resumo.data.por_ferramenta.map((f) => <li key={f.ferramenta || "sem"}>{f.ferramenta || "Sem consulta"}: {f.positivos} ajudaram, {f.negativos} avaliações negativas</li>)}
                      </ul>
                    )}
                    <button type="button" className="btn sm" disabled={baixando} data-testid="ia-joinha-exportar" onClick={() => void baixar("/ia/joinha/exportar", { nomePadrao: "avaliacoes-assistente.json", sucesso: "Avaliações exportadas", falha: "Não foi possível exportar as avaliações" })}>Exportar avaliações</button>
                  </>
                )}
              </div>
            )}
            <Aviso>Cada pessoa precisa confirmar o próprio celular e ativar o Assistente em «Minha conta › Celular e códigos». Sem a ativação, não há resposta.</Aviso>
            {erro && <Aviso tipo="dan">{erro}</Aviso>}
          </>
        )}
      </div>
    </Modal>
  );
}
