"""Process-scoped counters for check_webview.py, Windows x64.

Only the handle returned by CreateProcess for a newly assigned test job is
accepted. No system-wide process/handle list, object names, or external PID.
"""
from collections import Counter
import ctypes as C

import win32job

N = C.WinDLL("ntdll")
K = C.WinDLL("kernel32", use_last_error=True)
P = C.c_void_p
U32 = C.c_uint32


class Entry(C.Structure):
    _fields_ = [("handle", P), ("refs", C.c_size_t), ("pointers", C.c_size_t),
                ("access", U32), ("index", U32), ("attrs", U32), ("reserved", U32)]


class UnicodeString(C.Structure):
    _fields_ = [("length", C.c_ushort), ("capacity", C.c_ushort), ("data", P)]


class PrivateJobCounters:
    def __init__(self, job, proc):
        if not win32job.IsProcessInJob(proc, job) or C.sizeof(Entry) != 40:
            raise RuntimeError("requires a newly created private x64 job")
        self.process = P(int(proc))
        self.job = job
        self.pid = K.GetProcessId(self.process)
        self.children = set()
        self.types = self._type_catalog()
        self.panel_tid = None

    def _snapshot(self):
        size = 65536
        while size <= 16 << 20:
            buf = C.create_string_buffer(size)
            needed = U32()
            # ProcessHandleInformation. All counts come from one process snapshot.
            status = N.NtQueryInformationProcess(self.process, 51, buf, size, C.byref(needed))
            if status == 0:
                count = C.c_size_t.from_buffer(buf).value
                return (Entry * count).from_buffer(buf, 16)
            if status & 0xffffffff not in (0xc0000004, 0xc0000023):
                raise RuntimeError("process handle snapshot failed: %08x" % (status & 0xffffffff))
            size = max(size * 2, needed.value)
        raise RuntimeError("handle sample exceeds safety bound")

    @staticmethod
    def _type_catalog():
        # Kernel object type *schema* only. This call takes no PID and
        # does not enumerate system handles, processes or object instances.
        # Includes non-duplicable types such as EtwRegistration.
        buf = C.create_string_buffer(1 << 20)
        used = U32()
        if N.NtQueryObject(None, 3, buf, len(buf), C.byref(used)):
            raise RuntimeError("object type catalog unavailable")
        pos = 8
        labels = {}
        for _ in range(U32.from_buffer(buf).value):
            name = UnicodeString.from_buffer(buf, pos)
            index = C.c_ubyte.from_buffer(buf, pos + 90).value
            if (name.data != C.addressof(buf) + pos + 104 or name.length > name.capacity
                    or pos + 104 + name.capacity > used.value):
                raise RuntimeError("unexpected x64 object type schema")
            labels[index] = C.wstring_at(name.data, name.length // 2)
            pos += 104 + ((name.capacity + 7) & ~7)
        if not {"Process", "Thread", "Event"}.issubset(labels.values()):
            raise RuntimeError("incomplete object type catalog")
        return labels

    def _process_target(self, entry):
        # Match references held by Orbit against this job only. Never
        # close a handle in Orbit, retain a target, or enumerate other jobs.
        local = P()
        if not K.DuplicateHandle(self.process, P(entry.handle), P(-1), C.byref(local),
                                 0, False, 2):
            return "unavailable"
        try:
            pid = K.GetProcessId(local)
            if pid and pid in self.children:
                return "live_job_child" if pid in self.live else "exited_job_child"
            if pid:
                return "unmatched"
            return "no_query_rights"
        finally:
            K.CloseHandle(local)

    def _threads(self):
        # Enumerate only the threads of this process. No system thread snapshot.
        previous = P()
        tids = set()
        while True:
            current = P()
            status = N.NtGetNextThread(self.process, previous, 0x0800, 0, 0, C.byref(current))
            if previous:
                K.CloseHandle(previous)
            if status & 0xffffffff == 0x8000001a:  # STATUS_NO_MORE_ENTRIES
                return tids
            if status:
                raise RuntimeError("thread sample failed: %08x" % (status & 0xffffffff))
            tids.add(K.GetThreadId(current))
            previous = current

    def sample(self, panel_tid=None):
        if panel_tid:
            self.panel_tid = panel_tid
        self.live = set(win32job.QueryInformationJobObject(self.job, 3)) - {self.pid}
        self.children.update(self.live)
        entries = self._snapshot()
        targets = Counter()
        indices = Counter()
        for entry in entries:
            if self.types.get(entry.index) == "Process":
                targets[self._process_target(entry)] += 1
            indices[entry.index] += 1
        breakdown = {self.types.get(index, "unknown-%d" % index): n for index, n in indices.items()}
        tids = self._threads()
        return dict(objects=breakdown, process_targets=dict(targets), snapshot_handles=len(entries), threads=len(tids),
                    panel_thread_alive=self.panel_tid in tids)
