;; A guest of acme:later/later@1.0.0#twice, an async import, lowered both ways. run-sync(v), a sync
;; lift, and run-sync-lower(v), a callback lift, call it through a plain canon lower, which blocks
;; until the host completes it. run-async(v), a callback lift, calls it through an async lower, takes
;; the result at once when the call returned (status RETURNED), and otherwise waits for the subtask.
;;
;; Built with: wasm-tools parse async_import.wat -o async_import.wasm
(component
  (type $ft (func async (param "v" u32) (result u32)))
  (import "acme:later/later@1.0.0" (instance $later
    (export "twice" (func (type $ft)))))
  (alias export $later "twice" (func $twice))

  (core module $memmod (memory (export "mem") 1))
  (core instance $mi (instantiate $memmod))
  (alias core export $mi "mem" (core memory $mem))

  (core func $twice-sync (canon lower (func $twice)))
  (core func $twice-async (canon lower (func $twice) async (memory $mem)))
  (core func $tr (canon task.return (result u32)))
  (core func $wsnew (canon waitable-set.new))
  (core func $wjoin (canon waitable.join))

  (core module $m
    (import "" "mem" (memory 1))
    (import "" "twice-sync" (func $twice-sync (param i32) (result i32)))
    (import "" "twice-async" (func $twice-async (param i32 i32) (result i32)))
    (import "" "tr" (func $tr (param i32)))
    (import "" "wsnew" (func $wsnew (result i32)))
    (import "" "wjoin" (func $wjoin (param i32 i32)))
    (func (export "run-sync") (param i32) (result i32)
      local.get 0
      call $twice-sync)
    (func (export "run-sync-lower") (param i32) (result i32)
      (call $tr (call $twice-sync (local.get 0)))
      (i32.const 0))
    (func (export "run-async") (param i32) (result i32)
      (local $status i32)
      (local $ws i32)
      (local.set $status (call $twice-async (local.get 0) (i32.const 0)))
      (if (i32.eq (i32.and (local.get $status) (i32.const 0xf)) (i32.const 2))
        (then
          (call $tr (i32.load (i32.const 0)))
          (return (i32.const 0))))
      (local.set $ws (call $wsnew))
      (call $wjoin (i32.shr_u (local.get $status) (i32.const 4)) (local.get $ws))
      (i32.or (i32.const 2) (i32.shl (local.get $ws) (i32.const 4))))
    (func (export "cb") (param i32 i32 i32) (result i32)
      (call $tr (i32.load (i32.const 0)))
      (i32.const 0)))
  (core instance $i (instantiate $m (with "" (instance
    (export "mem" (memory $mem))
    (export "twice-sync" (func $twice-sync))
    (export "twice-async" (func $twice-async))
    (export "tr" (func $tr))
    (export "wsnew" (func $wsnew))
    (export "wjoin" (func $wjoin))))))

  (func (export "run-sync") (param "v" u32) (result u32)
    (canon lift (core func $i "run-sync")))
  (alias core export $i "cb" (core func $cb))
  (func (export "run-sync-lower") (type $ft)
    (canon lift (core func $i "run-sync-lower") async (callback $cb)))
  (func (export "run-async") (type $ft)
    (canon lift (core func $i "run-async") async (callback $cb)))
)
