#include "../../worker-service/Workers.h"
#include <sys/socket.h>
#include <string.h>

// The local echo helper uses the media launch modes (three descriptors).
// Zero means the launcher closed the channel without granting any rights.
static inline int receive_worker(int socket, int *fds) {
    union {
        struct cmsghdr alignment;
        char bytes[CMSG_SPACE(3 * sizeof(int))];
    } control = {0};
    char ok = 0;
    struct iovec payload = { &ok, 1 };
    struct msghdr msg = {0};
    msg.msg_iov = &payload;
    msg.msg_iovlen = 1;
    msg.msg_control = control.bytes;
    msg.msg_controllen = sizeof(control.bytes);
    ssize_t n = recvmsg(socket, &msg, 0);
    if (n <= 0) return (int)n;
    struct cmsghdr *c = CMSG_FIRSTHDR(&msg);
    if (ok != 1 || msg.msg_flags & MSG_CTRUNC || !c || c->cmsg_level != SOL_SOCKET ||
        c->cmsg_type != SCM_RIGHTS || c->cmsg_len != CMSG_LEN(3 * sizeof(int))) return -1;
    memcpy(fds, CMSG_DATA(c), 3 * sizeof(int));
    return 1;
}
