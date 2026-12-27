import test from 'node:test'
import assert from 'node:assert/strict'
import { desktopTotals, validToday } from '../lib/service.mjs'

test('daily summary accepts just finite counts and costs', () => {
  for (const value of [null, [], {calls:'1'}, {model:'x'}, {input:-1}, {cost:Infinity}, {calls:0.5}, {cost:{}}, {output:2**54}, {todayAt:0}]) assert.equal(validToday(value),false)
  assert(validToday({calls:0,cost:0,input:100,output:20}))
  assert(validToday({}))
})

test('highest valid quota only, no identity, cross-day rollover and no heartbeat re-dating', () => {
  const now = new Date(2026,10,4,0,0,5).getTime()
  const q = { readAt:now-80000, provider:'private', label:'private', usedPercent:97 }
  const quotas = [{...q,stale:true}, {...q,readAt:null}, {...q,pending:true}, {...q,readAt:now+1},
    {...q,resetAt:now}, {...q,readAt:now-86400000}, {...q,usedPercent:88}, {...q,usedPercent:0}]
  assert.deepEqual(desktopTotals({todayAt:now-7000,cost:10},quotas,now),{used:88,readAt:q.readAt,resetAt:0})
  assert.deepEqual(desktopTotals({todayAt:now,cost:0},null,now+90000),{})
  assert.deepEqual(desktopTotals({todayAt:now,cost:0},null,now+89999),{todayAt:now,cost:0})
  assert.deepEqual(desktopTotals({},[{...q,usedPercent:0,resetAt:now+1}],now),{used:0,readAt:q.readAt,resetAt:now+1})
})
