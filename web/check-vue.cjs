// Native TypeScript 7 checks the standalone modules. Vue SFCs and both
// entry points still need the JS compiler API for vue-tsc's language plugin.
require('vue-tsc').run(require.resolve('@typescript/typescript6/lib/tsc'))
