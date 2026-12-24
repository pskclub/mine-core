---
title: Health check ของ dependency ที่ framework มองไม่เห็น
summary: เพิ่มการเช็ค API ของคู่ค้าและ job ที่ค้างลงใน /readyz โดยที่มันล่มแล้ว service ไม่หลุดจาก load balancer และไม่ถูก restart
group: service
tags: [health check, readiness, liveness, readyz, healthz, degraded, critical, kubernetes, probe, partner api, stale job, job ไม่รัน, cache, timeout]
uses: [core.HealthCheck, core.IHealthModule, core.ModuleSet.HealthChecks, core.RegisterHealthRoutes, core.HealthOptions, core.JobRun, core.HTTPOptions]
related: [health, modules, deployment, jobs-store]
---

`/readyz` เช็ค database, cache และ storage ให้อยู่แล้ว แต่ไม่รู้ว่าระบบขนส่งของคู่ค้าล่ม หรือ job ที่ดึงราคาไม่สำเร็จมาตั้งแต่เมื่อเช้า ทั้งสองเรื่องมักรู้ตอนลูกค้าโทรมา

วิธีที่ดูง่ายที่สุดคือเพิ่มเช็คแล้วตอบ 503 ซึ่งทำให้เรื่องเล็กเป็นเรื่องใหญ่: คู่ค้าล่มห้านาที ทุก pod ของเราถูกถอดออกพร้อมกัน ทั้งที่งานเก้าในสิบอย่างยังทำได้

## module บอกว่าตัวเองพึ่งอะไร

ไม่ `Critical` แปลว่าล่มแล้วรายงาน `degraded` และยังตอบ 200 ถามตัวเองคำเดียวว่า instance นี้ยังทำงานของมันได้ไหมถ้าไม่มีสิ่งนั้น

[health.go · module](./health.go#module)

## เช็คอะไร

[health.go · checks](./health.go#checks)

`ranWithin` อ่านจากตาราง `job_runs` จึงใช้ได้เมื่อ runner เก็บ run ด้วย [jobstore](../../../docs/jobs-store.md) และตอบได้จากทุก process แม้ job จะรันอยู่ใน worker ตัวอื่น

## อย่าให้ probe กลายเป็น load

Kubernetes ถามทุกไม่กี่วินาทีต่อหนึ่ง pod ยี่สิบ pod ที่ถามทุกห้าวินาทีคือ 240 request ต่อนาทีไปที่คู่ค้า `Cached` ถามจริงอย่างมากครั้งเดียวต่อ `ttl` และระหว่างที่กำลังถาม probe อื่นได้คำตอบก่อนหน้าทันที

[health.go · cached](./health.go#cached)

## liveness ไม่แตะอะไรเลย

[health.go · probes](./health.go#probes)

```yaml
livenessProbe:
  httpGet: { path: /healthz, port: 8080 }
readinessProbe:
  httpGet: { path: /readyz, port: 8080 }
  periodSeconds: 5
  timeoutSeconds: 3        # ต้องมากกว่า probeTimeout
```

## จุดที่พลาดบ่อย

- ไม่ตั้ง `timeoutSeconds`: ค่า default ของ Kubernetes คือ 1 วินาที แต่ probe ของ framework รอได้ถึง 3 dependency ที่ไม่ critical แค่ตอบช้าก็ทำให้ pod ถูกถอดได้
- เช็คที่ไม่ส่ง `ctx` ต่อ: `HealthOptions.Timeout` ทำได้แค่ยกเลิก `ctx` ไม่ได้ทิ้งเช็คที่ไม่ยอมกลับ `/readyz` ทั้งหน้าจะรอจนมันเสร็จ
- เอา `/readyz` ไปใช้เป็น liveness: database สะดุดครั้งเดียว ทุก pod ถูก restart พร้อมกัน แล้วทุกตัวรุมต่อ database ที่เพิ่งฟื้น
- ใส่ `Critical: true` ให้ API ของคนอื่น: วันที่คู่ค้าล่ม เราก็ล่มไปด้วย
- ดูแค่ว่า job รันล่าสุดเมื่อไหร่: job ที่ fail ทุกชั่วโมงรันตรงเวลาเสมอ ต้องดูครั้งล่าสุดที่สำเร็จ
- `degraded` ตอบ 200 จึงไม่มีใครเห็นถ้าไม่มีอะไรอ่าน body: ตั้ง monitor ให้เตือนเมื่อ `status` ไม่ใช่ `up`
- ใน production ข้อความ error ของแต่ละเช็คถูกซ่อน เพราะอาจมี host หรือชื่อ user ติดมา ถ้าต้องการเห็นให้ตั้ง `Details` และเอา route ไปไว้หลัง gateway

## ทดสอบ

[health_test.go · degraded](./health_test.go#degraded)

database หายคือเรื่องที่ตอบ 503 จริง แต่ `/healthz` ยัง 200 เพราะ restart ไม่ช่วยอะไร

[health_test.go · critical](./health_test.go#critical)

[health_test.go · caching](./health_test.go#caching)
