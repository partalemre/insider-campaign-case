import { ref } from 'vue'

// Whether the person asked their system for less motion. When they did,
// nothing on the screen moves: dots, numbers and bars are simply where they
// belong. It follows the setting while the page is open.
const asked = window.matchMedia('(prefers-reduced-motion: reduce)')
export const still = ref(asked.matches)
asked.addEventListener('change', () => (still.value = asked.matches))
