import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { meQuery, useMe } from "../lib/session";
import { Modal } from "../ui/ui";
import { FUSO_BRASILIA, fmtHora } from "../lib/datas";
import { gravar, ler } from "../lib/armazenamento";

const ANTECEDENCIA = 10 * 60_000;
const MAX_TIMER = 2 ** 31 - 1;

/**
 * YT-11: com «Encerrar sessões fora do horário» ligado para a pessoa, avisa 10 minutos antes do fim da janela de acesso
 * (uma vez por janela) e, depois do fim, consulta o servidor, que já recusa a sessão e leva ao login.
 */
export function AvisoFimHorario() {
  const { data: me } = useMe();
  const qc = useQueryClient();
  const fimIso = me?.horario_encerra_em;
  const [aberto, setAberto] = useState(false);

  useEffect(() => {
    if (!fimIso) return;
    const fim = Date.parse(fimIso);
    const marca = `nitrous:aviso-horario:${fimIso}`;
    const jaAvisou = () => ler("sessao", marca) === "1";
    const timers: ReturnType<typeof setTimeout>[] = [];
    const agenda = (alvo: number, fn: () => void) => {
      const ms = alvo - Date.now();
      if (ms <= 0) fn();
      else if (ms <= MAX_TIMER) timers.push(setTimeout(fn, ms));
    };
    agenda(fim - ANTECEDENCIA, () => {
      if (Date.now() >= fim || jaAvisou()) return;
      gravar("sessao", marca, "1"); // sem armazenamento: o aviso vale só nesta tela
      setAberto(true);
    });
    agenda(fim + 3000, () => void qc.invalidateQueries({ queryKey: meQuery.queryKey }));
    return () => timers.forEach(clearTimeout);
  }, [fimIso, qc]);

  if (!fimIso) return null;
  const quando = fmtHora(fimIso, FUSO_BRASILIA);
  return (
    <Modal open={aberto} onClose={() => setAberto(false)} title={`Seu horário de acesso termina às ${quando}`}
      footer={<button className="btn primary" autoFocus onClick={() => setAberto(false)}>Entendi</button>}>
      <div role="alertdialog" aria-label="Aviso de fim do horário de acesso">
        <p style={{ margin: 0 }}>Faltam poucos minutos. Às {quando} você sai do sistema em todos os aparelhos. Salve o trabalho em andamento.</p>
      </div>
    </Modal>
  );
}
