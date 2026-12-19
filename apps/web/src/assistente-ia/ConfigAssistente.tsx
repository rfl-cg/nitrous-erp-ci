// WA-02: «Assistente › Configurações». Hoje guarda a chave da empresa para o time conversar com o Assistente pelo WhatsApp
// (desligada por padrão). Quem tem config.ia liga e desliga; cada pessoa ainda precisa aceitar em «Celular e códigos» (Minha conta).
import { WhatsappLogo } from "@phosphor-icons/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api } from "../lib/session";
import { Aviso } from "../ui/DuasEtapasPartes";
import { Modal, Spinner, Switch, useToast } from "../ui/ui";

const KEY = ["ia-config"] as const;

export default function ConfigAssistente({ open, onClose }: { open: boolean; onClose: () => void }) {
  const toast = useToast();
  const qc = useQueryClient();
  const [erro, setErro] = useState("");
  const config = useQuery({ queryKey: KEY, queryFn: () => api.call(api.client.GET("/ia/config")), enabled: open, staleTime: 0 });
  const salvar = useMutation({
    mutationFn: (ligado: boolean) => {
      const atual = config.data; // o interruptor só aparece com a configuração carregada (`c` abaixo)
      if (!atual) throw new Error("As configurações ainda não foram carregadas.");
      return api.call(api.client.PUT("/ia/config", { body: { ...atual, whatsapp_ligado: ligado } }));
    },
    onSuccess: (c) => {
      qc.setQueryData(KEY, c);
      setErro("");
      toast(c.whatsapp_ligado ? "Assistente pelo WhatsApp liberado" : "Assistente pelo WhatsApp desligado");
    },
    onError: (e) => setErro(e instanceof Error && e.message ? e.message : "Não foi possível salvar."),
  });
  const c = config.data;
  return (
    <Modal open={open} onClose={onClose} title="Configurações do Assistente" footer={<button className="btn" onClick={onClose}>Fechar</button>}>
      <div style={{ display: "grid", gap: 14 }} data-testid="ia-config">
        {config.isPending ? <Spinner /> : config.error || !c ? <p role="alert">Não foi possível carregar as configurações.</p> : (
          <>
            <div className="dfa-status">
              <span className="wi"><WhatsappLogo className="ic lg" /></span>
              <div style={{ flex: 1 }}>
                <b>Assistente pelo WhatsApp</b>
                <p>Libera o time para consultar estoque, preços, pedidos e saldos em aberto, e pedir ações, conversando com o número de WhatsApp do Nitrous. Usa as permissões de cada pessoa e o mesmo teto diário de IA da empresa. Ações só valem depois que a pessoa responde SIM.</p>
              </div>
              <Switch checked={!!c.whatsapp_ligado} label="Permitir o Assistente pelo WhatsApp" onChange={(v) => salvar.mutate(v)} />
            </div>
            <Aviso>Cada pessoa precisa confirmar o próprio celular e ligar o Assistente em «Minha conta › Celular e códigos». Quem não ligou não recebe resposta.</Aviso>
            {erro && <Aviso tipo="dan">{erro}</Aviso>}
          </>
        )}
      </div>
    </Modal>
  );
}
