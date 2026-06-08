-- Minimal init for headless tests: put the plugin on the runtimepath and set up.
-- The plugin root is passed in via BRAILLE_PLUGIN_ROOT by run.sh.
vim.opt.runtimepath:append(vim.env.BRAILLE_PLUGIN_ROOT)
require('braille').setup({})
