const STATUS_CARGA: Record<string, [string, string]> = { separando: ["Separando", "s-wait"], pronta: ["Pronta", "s-info"], em_rota: ["Em rota", "s-info"], concluida: ["Concluída", "s-ok"], cancelada: ["Cancelada", "s-cancel"] };
const PARADA: Record<string, [string, string]> = { pendente: ["A entregar", "s-draft"], chegou: ["No local", "s-info"], entregue: ["Entregue", "s-ok"], nao_entregue: ["Não entregue", "s-wait"], adiada: ["Adiada", "s-wait"] };

function rotulo(tabela: Record<string, [string, string]>, status: string): [string, string] {
  return Object.hasOwn(tabela, status) ? tabela[status]! : [status, "s-draft"];
}

export const statusCarga = (status: string) => rotulo(STATUS_CARGA, status);
export const statusParada = (status: string) => rotulo(PARADA, status);

export const rotuloMotivo: Record<string, string> = {
  fora_do_raio: "fora do raio do cliente",
  gps_impreciso: "GPS impreciso",
  sem_gps: "sem GPS",
  sem_ancora: "cliente sem ponto no mapa",
  ancora_nova: "ponto do cliente novo, a confirmar",
  ancora_corrigida: "ponto do cliente corrigido, a confirmar",
};
