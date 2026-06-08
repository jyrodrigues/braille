-- Auto-loaded entry point for braille.nvim. Defines the user-facing commands.
--
-- `:Braille` makes this NeoVim the sole instance Claude controls — health-checking and
-- auto-starting the daemon, then registering (see braille.register and PROTOCOL.md §9).
-- The toggle UI (`:BrailleTools`) is wired by a later task.
--
-- Guarded so sourcing twice (e.g. re-`:runtime`) does not redefine the command.
if vim.g.loaded_braille then
  return
end
vim.g.loaded_braille = true

vim.api.nvim_create_user_command('Braille', function()
  require('braille.register').enter()
end, {
  desc = 'Make this NeoVim the instance Claude controls (braille): register + auto-start the daemon',
})
