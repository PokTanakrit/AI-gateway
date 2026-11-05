# AI model gateway

## วิธีรัน

ต้องมี Go 1.26+ และ OpenAI API key รันจากโฟลเดอร์ `AI` ด้วย PowerShell:

```powershell
# ทำครั้งแรกเท่านั้น หากยังไม่มี .env
cp .env.example .env
# แก้ OPENAI_API_KEY ใน .env แล้วรัน
go run ./cmd
```

เปิดที่ `http://127.0.0.1:8080` หยุดด้วย `Ctrl+C` ไม่มี CLI flags; ตั้งค่าผ่าน `.env` หรือ environment variables ของ shell (ค่าใน shell มีลำดับสูงกว่า)

## Config

| ตัวแปร | ค่าเริ่มต้น | ความหมาย |
| --- | --- | --- |
| `OPENAI_API_KEY` | ต้องระบุ | API key สำหรับเรียก OpenAI |
| `OPENAI_MODEL` | `gpt-5.6-luna` | โมเดลจริง ต้องเป็นโมเดลที่ API project มีสิทธิ์ใช้ |
| `HTTP_ADDRESS` | `127.0.0.1:8080` | IP และ port ที่รับคำขอ |
| `MODEL_TIMEOUT` | `120s` | Timeout การเรียกโมเดล ต้องมากกว่า 0 และไม่เกิน `10m` |
| `DEPENDENCY_MAX_ATTEMPTS` | `3` | จำนวนครั้งที่ลองเรียก dependency รวมครั้งแรก รับค่า `1`–`10` |

ตัวอย่างเปลี่ยน port ชั่วคราว:

```powershell
go run ./cmd
```

## เรียก API

ตัวอย่างใช้ port เริ่มต้น เรียกจากอีก terminal ขณะบริการทำงาน


### Chat completion

`POST /v1/chat/completions` ต้องใช้ model alias `support-default` ซึ่งบริการจะแปลงเป็น `OPENAI_MODEL`

```bash
curl http://127.0.0.1:8080/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -d '{"model":"support-default","messages":[{"role":"user","content":"Hello"}],"stream":false}'
```

| พารามิเตอร์ | จำเป็น | รูปแบบ/ค่าที่รับ |
| --- | --- | --- |
| `model` | ใช่ | `"support-default"` เท่านั้น |
| `messages` | ใช่ | Array 1–500 รายการ มี `role` และ `content` (ข้อความ) หรือ `tool_calls` สำหรับ assistant |
| `tools` | ไม่ | Array ของ `{type:"function",function:{name,description,parameters,strict}}` |
| `tool_choice` | ไม่ | `"auto"`, `"none"`, `"required"` หรือ `{type:"function",function:{name:"..."}}` |
| `response_format` | ไม่ | `{type:"text"}`, `{type:"json_object"}` หรือ `{type:"json_schema",json_schema:{name,schema,strict}}` |
| `stream` | ไม่ | `false` (ค่าเริ่มต้น) หรือ `true` เพื่อรับ SSE |
| `stream_options` | ไม่ | `{include_usage:true}` ใช้กับ `stream:true` เท่านั้น |
| `temperature` / `top_p` | ไม่ | ช่วง `0`–`2` / `0`–`1` ตามลำดับ และขึ้นกับการรองรับของโมเดล |
| `max_completion_tokens` | ไม่ | จำนวนเต็มมากกว่า 0 |
| `parallel_tool_calls` | ไม่ | Boolean |

`messages[].role` รับ `system`, `developer`, `user`, `assistant`, `tool`; ข้อความจาก tool ต้องมี `tool_call_id` ตรงกับคำสั่งเรียก tool ของ assistant รองรับ header `X-Request-ID` สำหรับติดตามคำขอ และจำกัด request body ที่ 2 MiB

ผลลัพธ์มี `choices[].message` และอาจมี `tool_calls` ให้ Business เรียก tool แล้วส่งผลกลับมาใน completion ถัดไป Gateway ไม่เรียก tools อัตโนมัติ

### เรียก tool

`POST /v1/tools/execute` ต้องส่ง `user_id`, `name`, `arguments` ทั้งหมด โดย `arguments` เป็น JSON object และไม่รับ `user_id` ภายใน arguments

```bash
curl http://127.0.0.1:8080/v1/tools/execute \
  -H 'Content-Type: application/json' \
  -d '{"user_id":"customer-1","name":"check_customer_payment","arguments":{}}'
```

| `name` | `arguments` | ผลลัพธ์ |
| --- | --- | --- |
| `get_customer_history` | `{}` | ข้อมูลลูกค้า ประวัติข้อความ และ `found` |
| `check_customer_payment` | `{}` | รายการชำระเงิน mock พร้อม `source:"mock"` และ `found` |
| `list_knowledge` | `{"topic":""}` หรือ `{"topic":"billing"}` | รายการ metadata ของเอกสาร ยังไม่มีเนื้อหา |
| `read_knowledge` | `{"document_id":"billing/index.md"}` | เอกสารพร้อม `content` ใช้ ID จากรายการ knowledge |



