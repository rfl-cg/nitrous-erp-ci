/** Sem acento e em minúsculas, para a busca: «opcoes auxiliares» acha «Opções auxiliares». */
export const semAcento = (s: string) => s.normalize("NFD").replace(/[\u0300-\u036f]/g, "").toLowerCase();
